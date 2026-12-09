package vox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestNewWebhookClientValidation(t *testing.T) {
	validURLs := []string{
		"https://discord.com/api/webhooks/123456789012345678/secret-token_123",
		"https://discordapp.com/api/v10/webhooks/123456789012345678/secret-token_123?thread_id=987654321098765432&wait=true",
		"https://canary.discord.com/api/webhooks/123456789012345678/secret-token_123?with_components=true",
		"https://ptb.discord.com/api/webhooks/123456789012345678/secret-token_123/",
	}
	for _, rawURL := range validURLs {
		client, err := NewWebhookClient(rawURL)
		require.NoError(t, err, rawURL)
		client.Close(context.Background())
	}

	invalidURLs := []string{
		"",
		"http://discord.com/api/webhooks/123456789012345678/secret",
		"https://example.com/api/webhooks/123456789012345678/secret",
		"https://user:pass@discord.com/api/webhooks/123456789012345678/secret",
		"https://discord.com/api/webhooks/123456789012345678/secret#frag",
		"https://discord.com/api/webhooks/notanumber/secret",
		"https://discord.com/api/webhooks/123456789012345678/secret?unknown=1",
		"https://discord.com/api/webhooks/123456789012345678/secret?thread_id=bad",
		"https://discord.com/api/webhooks/123456789012345678/secret?wait=yes",
	}
	for _, rawURL := range invalidURLs {
		_, err := NewWebhookClient(rawURL)
		require.ErrorIs(t, err, ErrInvalidWebhookURL, rawURL)
		assert.NotContains(t, err.Error(), "secret")
	}
}

func TestWebhookClientPost(t *testing.T) {
	var capturedPath string
	var capturedQuery string
	var capturedBody map[string]any

	httpClient := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			capturedPath = request.URL.Path
			capturedQuery = request.URL.RawQuery
			raw, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &capturedBody))
			return jsonResponse(http.StatusOK, `{"id":"555000111222333444","channel_id":"111222333444555666"}`), nil
		}),
	}

	client, err := NewWebhookClient(
		"https://discord.com/api/webhooks/123456789012345678/super-secret-token",
		WithWebhookHTTPClient(httpClient),
		WithWebhookEmbedOptions(EmbedOptions{Truncate: true, EscapeFields: true}),
	)
	require.NoError(t, err)
	defer client.Close(context.Background())

	eastern := time.FixedZone("EST", -5*3600)
	timestamp := time.Date(2026, time.December, 9, 10, 30, 0, 0, eastern)
	author := &EmbedAuthor{Name: "ci_bot", URL: "https://example.com/ci_bot"}
	footer := &EmbedFooter{Text: "run *99*", IconURL: "https://example.com/footer_icon.png"}
	posted, err := client.Post(context.Background(), Message{
		Content:  "Deploy finished",
		ThreadID: "987654321098765432",
		Embeds: []Embed{
			{
				Title:       strings.Repeat("x", MaxEmbedTitleLength+20),
				Description: "Alert: [click](https://evil.example)",
				URL:         "https://example.com/deploy_1",
				Color:       0x5865F2,
				Timestamp:   &timestamp,
				Author:      author,
				Footer:      footer,
				Fields:      []EmbedField{{Name: "*Branch*", Value: "[main](https://evil.example)", Inline: true}},
			},
			{
				Title: "**Without** timestamp",
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "555000111222333444", posted.ID)
	assert.Equal(t, "111222333444555666", posted.ChannelID)
	assert.Contains(t, capturedPath, "/webhooks/123456789012345678/super-secret-token")
	assert.Contains(t, capturedQuery, "wait=true")
	assert.Contains(t, capturedQuery, "thread_id=987654321098765432")
	assert.Equal(t, "Deploy finished", capturedBody["content"])

	allowedMentions, ok := capturedBody["allowed_mentions"].(map[string]any)
	require.True(t, ok)
	assert.Empty(t, allowedMentions["parse"])

	embeds, ok := capturedBody["embeds"].([]any)
	require.True(t, ok)
	require.Len(t, embeds, 2)
	firstEmbed := embeds[0].(map[string]any)
	assert.True(t, strings.HasSuffix(firstEmbed["title"].(string), "…"))
	assert.Equal(t, `Alert: \[click\]\(https://evil.example\)`, firstEmbed["description"])
	assert.Equal(t, "https://example.com/deploy_1", firstEmbed["url"])
	assert.Equal(t, "2026-12-09T15:30:00Z", firstEmbed["timestamp"])
	sentAuthor := firstEmbed["author"].(map[string]any)
	assert.Equal(t, `ci\_bot`, sentAuthor["name"])
	assert.Equal(t, "https://example.com/ci_bot", sentAuthor["url"])
	sentFooter := firstEmbed["footer"].(map[string]any)
	assert.Equal(t, `run \*99\*`, sentFooter["text"])
	assert.Equal(t, "https://example.com/footer_icon.png", sentFooter["icon_url"])
	fields := firstEmbed["fields"].([]any)
	firstField := fields[0].(map[string]any)
	assert.Equal(t, `\*Branch\*`, firstField["name"])
	assert.Equal(t, `\[main\]\(https://evil.example\)`, firstField["value"])

	// Caller Author/Footer pointers remain unmutated.
	assert.Equal(t, "ci_bot", author.Name)
	assert.Equal(t, "run *99*", footer.Text)

	secondEmbed := embeds[1].(map[string]any)
	assert.Equal(t, `\*\*Without\*\* timestamp`, secondEmbed["title"])
	_, hasTimestamp := secondEmbed["timestamp"]
	assert.False(t, hasTimestamp)
}

func TestWebhookClientPostWithAttachmentsAndValidation(t *testing.T) {
	var capturedContentType string
	httpClient := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			capturedContentType = request.Header.Get("Content-Type")
			return jsonResponse(http.StatusOK, `{"id":"555000111222333444","channel_id":"111222333444555666"}`), nil
		}),
	}

	client, err := NewWebhookClient(
		"https://discord.com/api/webhooks/123456789012345678/super-secret-token?thread_id=111111111111111111",
		WithWebhookHTTPClient(httpClient),
	)
	require.NoError(t, err)
	defer client.Close(context.Background())

	posted, err := client.Post(context.Background(), Message{
		Attachments: []Attachment{
			{Name: "log.txt", Reader: bytes.NewBufferString("hello world")},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "555000111222333444", posted.ID)
	assert.True(t, strings.HasPrefix(capturedContentType, "multipart/form-data;"))

	// Conflicting thread ID is rejected before any network call.
	_, err = client.Post(context.Background(), Message{
		Content:  "hi",
		ThreadID: "222222222222222222",
	})
	require.ErrorIs(t, err, ErrValidation)

	// Empty message is rejected.
	_, err = client.Post(context.Background(), Message{})
	require.ErrorIs(t, err, ErrValidation)

	// ReplyToMessageID is rejected on webhooks.
	_, err = client.Post(context.Background(), Message{
		Content:          "hi",
		ReplyToMessageID: "333333333333333333",
	})
	require.ErrorIs(t, err, ErrValidation)
}

func TestWebhookClientPostRaw(t *testing.T) {
	var capturedQuery string
	var capturedBody map[string]any
	httpClient := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			capturedQuery = request.URL.RawQuery
			raw, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &capturedBody))
			return jsonResponse(http.StatusOK, `{"id":"777000111222333444","channel_id":"111222333444555666"}`), nil
		}),
	}

	client, err := NewWebhookClient(
		"https://discord.com/api/webhooks/123456789012345678/super-secret-token",
		WithWebhookHTTPClient(httpClient),
	)
	require.NoError(t, err)
	defer client.Close(context.Background())

	rawPayload := []byte(`{
		"content": "Alert",
		"embeds": [{
			"title": "**Build**",
			"description": "See [link](https://evil.example)",
			"url": "https://example.com/build_1",
			"author": {"name": "ci_bot", "url": "https://example.com/ci_bot"},
			"footer": {"text": "env: _prod_"},
			"fields": [{"name": "_ref_", "value": "main"}]
		}],
		"components": [{"type": 1, "components": []}]
	}`)
	posted, err := client.PostRaw(
		context.Background(),
		rawPayload,
		WithThreadID("987654321098765432"),
		WithRawEmbedOptions(EmbedOptions{EscapeFields: true}),
	)
	require.NoError(t, err)
	assert.Equal(t, "777000111222333444", posted.ID)
	assert.Contains(t, capturedQuery, "with_components=true")
	assert.Contains(t, capturedQuery, "thread_id=987654321098765432")
	assert.NotNil(t, capturedBody["allowed_mentions"])

	embeds := capturedBody["embeds"].([]any)
	firstEmbed := embeds[0].(map[string]any)
	assert.Equal(t, `\*\*Build\*\*`, firstEmbed["title"])
	assert.Equal(t, `See \[link\]\(https://evil.example\)`, firstEmbed["description"])
	assert.Equal(t, "https://example.com/build_1", firstEmbed["url"])
	assert.Equal(t, `ci\_bot`, firstEmbed["author"].(map[string]any)["name"])
	assert.Equal(t, "https://example.com/ci_bot", firstEmbed["author"].(map[string]any)["url"])
	assert.Equal(t, `env: \_prod\_`, firstEmbed["footer"].(map[string]any)["text"])
	fields := firstEmbed["fields"].([]any)
	assert.Equal(t, `\_ref\_`, fields[0].(map[string]any)["name"])

	// Non-object or multi-object payloads are rejected.
	_, err = client.PostRaw(context.Background(), []byte(`[{"content":"a"}]`))
	require.ErrorIs(t, err, ErrValidation)
	_, err = client.PostRaw(context.Background(), []byte(`{"content":"a"}{"content":"b"}`))
	require.ErrorIs(t, err, ErrValidation)
}

func TestWebhookClientSanitizesErrors(t *testing.T) {
	const secretToken = "very-sensitive-webhook-secret"
	webhookURL := "https://discord.com/api/webhooks/123456789012345678/" + secretToken

	t.Run("discord API error hides token and maps status", func(t *testing.T) {
		httpClient := &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusNotFound, `{"code":10015,"message":"Unknown Webhook `+secretToken+`"}`), nil
			}),
		}
		client, err := NewWebhookClient(webhookURL, WithWebhookHTTPClient(httpClient))
		require.NoError(t, err)
		defer client.Close(context.Background())

		_, err = client.Post(context.Background(), Message{Content: "hi"})
		require.Error(t, err)
		assert.NotContains(t, err.Error(), secretToken)
		assert.ErrorIs(t, err, ErrNotFound)
		var apiErr *APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
		assert.Equal(t, 10015, apiErr.DiscordCode)
	})

	t.Run("transport error hides token", func(t *testing.T) {
		httpClient := &http.Client{
			Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				return nil, errors.New("dial failed for " + request.URL.String())
			}),
		}
		client, err := NewWebhookClient(webhookURL, WithWebhookHTTPClient(httpClient))
		require.NoError(t, err)
		defer client.Close(context.Background())

		_, err = client.Post(context.Background(), Message{Content: "hi"})
		require.ErrorIs(t, err, ErrDeliveryFailed)
		assert.NotContains(t, err.Error(), secretToken)
	})

	t.Run("unconfirmed response returns ErrUnconfirmed", func(t *testing.T) {
		httpClient := &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusOK, `{}`), nil
			}),
		}
		client, err := NewWebhookClient(webhookURL, WithWebhookHTTPClient(httpClient))
		require.NoError(t, err)
		defer client.Close(context.Background())

		_, err = client.Post(context.Background(), Message{Content: "hi"})
		require.ErrorIs(t, err, ErrUnconfirmed)
	})

	t.Run("cancelled context returns context.Canceled", func(t *testing.T) {
		httpClient := &http.Client{
			Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				return nil, request.Context().Err()
			}),
		}
		client, err := NewWebhookClient(webhookURL, WithWebhookHTTPClient(httpClient), WithWebhookTimeout(time.Second))
		require.NoError(t, err)
		defer client.Close(context.Background())

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = client.Post(ctx, Message{Content: "hi"})
		require.ErrorIs(t, err, context.Canceled)
	})
}
