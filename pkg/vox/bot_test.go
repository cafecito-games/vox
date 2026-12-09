package vox

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewBotClientValidation(t *testing.T) {
	_, err := NewBotClient("")
	require.ErrorIs(t, err, ErrValidation)

	_, err = NewBotClient("   ")
	require.ErrorIs(t, err, ErrValidation)
}

func TestBotClientSendEditDeleteByChannelID(t *testing.T) {
	var requests []string
	var lastMethod string
	var lastBody map[string]any

	httpClient := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			requests = append(requests, request.Method+" "+request.URL.Path)
			lastMethod = request.Method
			if request.Body != nil {
				raw, err := io.ReadAll(request.Body)
				require.NoError(t, err)
				if len(raw) > 0 {
					lastBody = nil
					_ = json.Unmarshal(raw, &lastBody)
				}
			}

			switch {
			case request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/channels/111222333444555666/messages"):
				return jsonResponse(http.StatusOK, `{"id":"999000111222333444","channel_id":"111222333444555666","guild_id":"777888999000111222"}`), nil
			case request.Method == http.MethodPatch && strings.HasSuffix(request.URL.Path, "/channels/111222333444555666/messages/999000111222333444"):
				return jsonResponse(http.StatusOK, `{"id":"999000111222333444","channel_id":"111222333444555666","guild_id":"777888999000111222"}`), nil
			case request.Method == http.MethodDelete && strings.HasSuffix(request.URL.Path, "/channels/111222333444555666/messages/999000111222333444"):
				return &http.Response{
					StatusCode: http.StatusNoContent,
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			default:
				return jsonResponse(http.StatusNotFound, `{"message":"unexpected route"}`), nil
			}
		}),
	}

	client, err := NewBotClient(
		"test-bot-token",
		WithHTTPClient(httpClient),
		WithEmbedOptions(EmbedOptions{Truncate: true, EscapeFields: true}),
	)
	require.NoError(t, err)
	defer client.Close(context.Background())

	timestamp := time.Date(2026, time.December, 9, 15, 30, 0, 0, time.UTC)
	author := &EmbedAuthor{Name: "release_bot", URL: "https://example.com/release_bot"}
	footer := &EmbedFooter{Text: "cluster *us-east*"}
	posted, err := client.SendMessage(context.Background(), "111222333444555666", Message{
		Content:          "Hello from library",
		ReplyToMessageID: "888000111222333444",
		Embeds: []Embed{
			{
				Title:       "**Status**",
				Description: "Check [details](https://evil.example)",
				URL:         "https://example.com/status_1",
				Color:       0x2F7D4B,
				Timestamp:   &timestamp,
				Author:      author,
				Footer:      footer,
				Fields:      []EmbedField{{Name: "*Env*", Value: "prod_1"}},
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "999000111222333444", posted.ID)
	assert.Equal(t, "111222333444555666", posted.ChannelID)
	assert.Equal(t, "https://discord.com/channels/777888999000111222/111222333444555666/999000111222333444", posted.JumpURL)
	// Direct channel ID should not trigger guild discovery calls.
	require.Len(t, requests, 1)
	assert.Equal(t, http.MethodPost, lastMethod)
	assert.Equal(t, "Hello from library", lastBody["content"])
	allowedMentions := lastBody["allowed_mentions"].(map[string]any)
	assert.Empty(t, allowedMentions["parse"])
	ref := lastBody["message_reference"].(map[string]any)
	assert.Equal(t, "888000111222333444", ref["message_id"])
	sentEmbeds := lastBody["embeds"].([]any)
	require.Len(t, sentEmbeds, 1)
	sentEmbed := sentEmbeds[0].(map[string]any)
	assert.Equal(t, "2026-12-09T15:30:00Z", sentEmbed["timestamp"])
	assert.Equal(t, `\*\*Status\*\*`, sentEmbed["title"])
	assert.Equal(t, `Check \[details\]\(https://evil.example\)`, sentEmbed["description"])
	assert.Equal(t, "https://example.com/status_1", sentEmbed["url"])
	assert.Equal(t, `release\_bot`, sentEmbed["author"].(map[string]any)["name"])
	assert.Equal(t, "https://example.com/release_bot", sentEmbed["author"].(map[string]any)["url"])
	assert.Equal(t, `cluster \*us-east\*`, sentEmbed["footer"].(map[string]any)["text"])
	sentFields := sentEmbed["fields"].([]any)
	assert.Equal(t, `\*Env\*`, sentFields[0].(map[string]any)["name"])
	assert.Equal(t, `prod\_1`, sentFields[0].(map[string]any)["value"])
	assert.Equal(t, "release_bot", author.Name)
	assert.Equal(t, "cluster *us-east*", footer.Text)

	// Edit message content and clear embeds.
	updatedContent := "Updated content"
	emptyEmbeds := []Embed{}
	edited, err := client.EditMessage(context.Background(), "111222333444555666", "999000111222333444", MessageEdit{
		Content: &updatedContent,
		Embeds:  &emptyEmbeds,
	})
	require.NoError(t, err)
	assert.Equal(t, "999000111222333444", edited.ID)
	assert.Equal(t, http.MethodPatch, lastMethod)
	assert.Equal(t, "Updated content", lastBody["content"])
	clearedEmbeds, ok := lastBody["embeds"].([]any)
	require.True(t, ok)
	assert.Empty(t, clearedEmbeds)

	// Delete message.
	err = client.DeleteMessage(context.Background(), "111222333444555666", "999000111222333444")
	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, lastMethod)
}

func TestBotClientChannelNameResolutionAndAttachments(t *testing.T) {
	var capturedContentType string
	httpClient := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			switch {
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/gateway/bot"):
				return jsonResponse(http.StatusOK, `{"url":"wss://gateway.discord.gg","shards":1,"session_start_limit":{"total":1000,"remaining":999,"reset_after":14400000,"max_concurrency":1}}`), nil
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/users/@me/guilds"):
				return jsonResponse(http.StatusOK, `[{"id":"100000000000000001","name":"Main"}]`), nil
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/guilds/100000000000000001/channels"):
				return jsonResponse(http.StatusOK, `[{"id":"200000000000000002","type":0,"name":"deployments"}]`), nil
			case request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/channels/200000000000000002/messages"):
				capturedContentType = request.Header.Get("Content-Type")
				return jsonResponse(http.StatusOK, `{"id":"300000000000000003","channel_id":"200000000000000002"}`), nil
			default:
				return jsonResponse(http.StatusNotFound, `{"message":"not found"}`), nil
			}
		}),
	}

	client, err := NewBotClient("test-bot-token", WithHTTPClient(httpClient))
	require.NoError(t, err)
	defer client.Close(context.Background())

	posted, err := client.SendMessage(context.Background(), "#deployments", Message{
		Content: "Release notes attached",
		Attachments: []Attachment{
			{Name: "notes.md", Reader: bytes.NewBufferString("# v1.2.3")},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "300000000000000003", posted.ID)
	assert.Equal(t, "200000000000000002", posted.ChannelID)
	assert.True(t, strings.HasPrefix(capturedContentType, "multipart/form-data;"))

	// Missing channel returns ErrNotFound.
	_, err = client.SendMessage(context.Background(), "#nonexistent", Message{Content: "hi"})
	require.ErrorIs(t, err, ErrNotFound)
}

func TestBotClientChannelNameResolutionAcrossShards(t *testing.T) {
	httpClient := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			switch {
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/gateway/bot"):
				return jsonResponse(http.StatusOK, `{"url":"wss://gateway.discord.gg","shards":2,"session_start_limit":{"total":1000,"remaining":999,"reset_after":14400000,"max_concurrency":2}}`), nil
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/users/@me/guilds"):
				switch request.URL.Query().Get("shard") {
				case "0":
					return jsonResponse(http.StatusOK, `[{"id":"100000000000000001","name":"Guild Zero"}]`), nil
				case "1":
					return jsonResponse(http.StatusOK, `[{"id":"100000000000000002","name":"Guild One"}]`), nil
				default:
					return jsonResponse(http.StatusOK, `[]`), nil
				}
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/guilds/100000000000000001/channels"):
				return jsonResponse(http.StatusOK, `[{"id":"200000000000000001","type":0,"name":"shared"}]`), nil
			case request.Method == http.MethodGet && strings.HasSuffix(request.URL.Path, "/guilds/100000000000000002/channels"):
				return jsonResponse(http.StatusOK, `[{"id":"200000000000000002","type":0,"name":"shared"},{"id":"200000000000000003","type":0,"name":"shard-one-only"}]`), nil
			case request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/channels/200000000000000003/messages"):
				return jsonResponse(http.StatusOK, `{"id":"300000000000000003","channel_id":"200000000000000003"}`), nil
			default:
				return jsonResponse(http.StatusNotFound, `{"message":"not found"}`), nil
			}
		}),
	}

	client, err := NewBotClient("test-bot-token", WithHTTPClient(httpClient))
	require.NoError(t, err)
	defer client.Close(context.Background())

	// Channel located only in shard 1 is resolved and delivered.
	posted, err := client.SendMessage(context.Background(), "#shard-one-only", Message{Content: "hello shard 1"})
	require.NoError(t, err)
	assert.Equal(t, "300000000000000003", posted.ID)
	assert.Equal(t, "200000000000000003", posted.ChannelID)

	// Duplicate channel name split across shard 0 and shard 1 returns an ambiguity error.
	_, err = client.SendMessage(context.Background(), "#shared", Message{Content: "hello"})
	require.ErrorIs(t, err, ErrValidation)
	assert.Contains(t, err.Error(), "ambiguous")
}

func TestBotClientValidationAndErrorMapping(t *testing.T) {
	statusCode := http.StatusForbidden
	httpClient := &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return jsonResponse(statusCode, `{"code":50013,"message":"Missing Permissions"}`), nil
		}),
	}

	client, err := NewBotClient("test-bot-token", WithHTTPClient(httpClient))
	require.NoError(t, err)
	defer client.Close(context.Background())

	// Validation errors fail before any HTTP call.
	_, err = client.SendMessage(context.Background(), "111222333444555666", Message{})
	require.ErrorIs(t, err, ErrValidation)

	_, err = client.SendMessage(context.Background(), "111222333444555666", Message{Content: "hi", ThreadID: "222333444555666777"})
	require.ErrorIs(t, err, ErrValidation)

	_, err = client.EditMessage(context.Background(), "111222333444555666", "not-a-snowflake", MessageEdit{})
	require.ErrorIs(t, err, ErrValidation)

	_, err = client.EditMessage(context.Background(), "111222333444555666", "999000111222333444", MessageEdit{})
	require.ErrorIs(t, err, ErrValidation)

	err = client.DeleteMessage(context.Background(), "111222333444555666", "bad")
	require.ErrorIs(t, err, ErrValidation)

	// 403 -> ErrForbidden + APIError.
	_, err = client.SendMessage(context.Background(), "111222333444555666", Message{Content: "hi"})
	require.ErrorIs(t, err, ErrForbidden)
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	assert.Equal(t, 50013, apiErr.DiscordCode)
	assert.Equal(t, "Missing Permissions", apiErr.Message)

	// 401 -> ErrUnauthorized.
	statusCode = http.StatusUnauthorized
	err = client.DeleteMessage(context.Background(), "111222333444555666", "999000111222333444")
	require.ErrorIs(t, err, ErrUnauthorized)
}
