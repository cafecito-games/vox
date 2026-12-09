package vox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	disgodiscord "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
)

const (
	defaultWebhookTimeout = 20 * time.Second
	suppressedMentionsRaw = `{"parse":[]}`
)

var webhookPathPattern = regexp.MustCompile(`^/api/(?:v[0-9]+/)?webhooks/([0-9]+)/([A-Za-z0-9_-]+)/?$`)

type webhookConfig struct {
	httpClient   *http.Client
	timeout      time.Duration
	embedOptions EmbedOptions
}

// WebhookOption configures a WebhookClient.
type WebhookOption func(*webhookConfig)

// WithWebhookHTTPClient sets a custom HTTP client for webhook requests.
// If the provided client has no CheckRedirect handler, redirects are disabled automatically.
func WithWebhookHTTPClient(httpClient *http.Client) WebhookOption {
	return func(config *webhookConfig) {
		config.httpClient = httpClient
	}
}

// WithWebhookTimeout sets the default HTTP timeout for webhook requests when no custom
// HTTP client is supplied.
func WithWebhookTimeout(timeout time.Duration) WebhookOption {
	return func(config *webhookConfig) {
		if timeout > 0 {
			config.timeout = timeout
		}
	}
}

// WithWebhookEmbedOptions sets default embed preprocessing options (truncation and
// markdown escaping) for messages sent by the WebhookClient.
func WithWebhookEmbedOptions(embedOptions EmbedOptions) WebhookOption {
	return func(config *webhookConfig) {
		config.embedOptions = embedOptions
	}
}

type rawPostConfig struct {
	threadID     string
	attachments  []Attachment
	embedOptions *EmbedOptions
}

// RawPostOption configures a single WebhookClient.PostRaw call.
type RawPostOption func(*rawPostConfig)

// WithThreadID targets a specific Discord thread for a raw webhook post.
func WithThreadID(threadID string) RawPostOption {
	return func(config *rawPostConfig) {
		config.threadID = threadID
	}
}

// WithAttachments attaches one or more files to a raw webhook post.
func WithAttachments(attachments ...Attachment) RawPostOption {
	return func(config *rawPostConfig) {
		config.attachments = append(config.attachments, attachments...)
	}
}

// WithRawEmbedOptions overrides the client's default EmbedOptions for a single raw webhook post.
func WithRawEmbedOptions(embedOptions EmbedOptions) RawPostOption {
	return func(config *rawPostConfig) {
		copyOptions := embedOptions
		config.embedOptions = &copyOptions
	}
}

// WebhookClient posts messages to a Discord incoming webhook URL without requiring a bot token.
// Request logging is disabled and transport errors are sanitized so the webhook token is never exposed.
type WebhookClient struct {
	id           snowflake.ID
	token        string
	threadID     snowflake.ID
	components   bool
	embedOptions EmbedOptions
	restClient   rest.Client
}

// NewWebhookClient validates a Discord incoming webhook URL and returns a ready-to-use client.
func NewWebhookClient(rawURL string, options ...WebhookOption) (*WebhookClient, error) {
	id, token, threadID, components, err := parseWebhookURL(rawURL)
	if err != nil {
		return nil, err
	}

	config := webhookConfig{
		timeout: defaultWebhookTimeout,
	}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}

	var httpClient *http.Client
	if config.httpClient != nil {
		copied := *config.httpClient
		if copied.CheckRedirect == nil {
			copied.CheckRedirect = disableRedirects
		}
		httpClient = &copied
	} else {
		httpClient = &http.Client{
			Timeout:       config.timeout,
			CheckRedirect: disableRedirects,
		}
	}

	discardLogger := slog.New(slog.DiscardHandler)
	restClient := rest.NewClient("",
		rest.WithLogger(discardLogger),
		rest.WithRateLimiterConfigOpts(rest.WithRateLimiterLogger(discardLogger)),
		rest.WithHTTPClient(httpClient),
	)

	return &WebhookClient{
		id:           id,
		token:        token,
		threadID:     threadID,
		components:   components,
		embedOptions: config.embedOptions,
		restClient:   restClient,
	}, nil
}

// Close releases underlying HTTP and rate-limiter resources.
func (client *WebhookClient) Close(ctx context.Context) {
	if client == nil || client.restClient == nil {
		return
	}
	client.restClient.Close(ctx)
}

// Post sends a structured Message to the webhook and waits for Discord to confirm delivery.
func (client *WebhookClient) Post(ctx context.Context, message Message) (*PostedMessage, error) {
	if client == nil || client.restClient == nil {
		return nil, validationError("webhook client is nil")
	}
	if message.ReplyToMessageID != "" {
		return nil, validationError("ReplyToMessageID is only supported by BotClient, not webhooks")
	}

	threadID, err := client.resolveThreadID(message.ThreadID)
	if err != nil {
		return nil, err
	}

	files, err := validateAttachments(message.Attachments)
	if err != nil {
		return nil, err
	}

	allowedMentions, err := toDisgoAllowedMentions(message.AllowedMentions)
	if err != nil {
		return nil, err
	}

	embedOptions := resolveEmbedOptions(message.EmbedOptions, client.embedOptions)
	embeds, err := prepareDisgoEmbeds(message.Embeds, embedOptions)
	if err != nil {
		return nil, err
	}

	if message.Content == "" && len(embeds) == 0 && len(files) == 0 {
		return nil, validationError("provide content, embeds, or attachments to post")
	}

	payload := map[string]any{
		"allowed_mentions": allowedMentions,
	}
	if message.Content != "" {
		payload["content"] = message.Content
	}
	if len(embeds) > 0 {
		payload["embeds"] = embeds
	}
	if message.TTS {
		payload["tts"] = true
	}

	var body any = payload
	if len(files) > 0 {
		body, err = disgodiscord.PayloadWithFiles(payload, files...)
		if err != nil {
			return nil, fmt.Errorf("build webhook attachment upload: %w", err)
		}
	}

	return client.postBody(ctx, body, threadID, false)
}

// PostRaw sends a raw Discord webhook JSON object payload and waits for Discord to confirm delivery.
// Mentions are suppressed by default unless the payload explicitly sets allowed_mentions.
func (client *WebhookClient) PostRaw(ctx context.Context, payload []byte, options ...RawPostOption) (*PostedMessage, error) {
	if client == nil || client.restClient == nil {
		return nil, validationError("webhook client is nil")
	}

	var config rawPostConfig
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}

	threadID, err := client.resolveThreadID(config.threadID)
	if err != nil {
		return nil, err
	}

	files, err := validateAttachments(config.attachments)
	if err != nil {
		return nil, err
	}

	rawObject, err := decodeSingleJSONObject(payload)
	if err != nil {
		return nil, err
	}

	if len(rawObject["allowed_mentions"]) == 0 || strings.TrimSpace(string(rawObject["allowed_mentions"])) == "null" {
		rawObject["allowed_mentions"] = json.RawMessage(suppressedMentionsRaw)
	}

	embedOptions := resolveEmbedOptions(config.embedOptions, client.embedOptions)
	if err := prepareRawPayloadEmbeds(rawObject, embedOptions); err != nil {
		return nil, err
	}

	hasComponents := len(rawObject["components"]) > 0 && strings.TrimSpace(string(rawObject["components"])) != "null"

	var body any = rawObject
	if len(files) > 0 {
		body, err = disgodiscord.PayloadWithFiles(rawObject, files...)
		if err != nil {
			return nil, fmt.Errorf("build webhook attachment upload: %w", err)
		}
	}

	return client.postBody(ctx, body, threadID, hasComponents)
}

func (client *WebhookClient) resolveThreadID(rawThreadID string) (snowflake.ID, error) {
	var explicitThreadID snowflake.ID
	if strings.TrimSpace(rawThreadID) != "" {
		var ok bool
		explicitThreadID, ok = parseSnowflake(rawThreadID)
		if !ok {
			return 0, validationError("thread ID %q must be a valid Discord snowflake", rawThreadID)
		}
	}
	if explicitThreadID != 0 && client.threadID != 0 && client.threadID != explicitThreadID {
		return 0, validationError("thread ID %s conflicts with thread_id in webhook URL", explicitThreadID)
	}
	if explicitThreadID != 0 {
		return explicitThreadID, nil
	}
	return client.threadID, nil
}

func (client *WebhookClient) postBody(
	ctx context.Context,
	body any,
	threadID snowflake.ID,
	withComponents bool,
) (*PostedMessage, error) {
	query := (rest.CreateWebhookMessageParams{
		Wait:           true,
		ThreadID:       threadID,
		WithComponents: withComponents || client.components,
	}).ToQueryValues()

	var discordMessage disgodiscord.Message
	err := client.restClient.Do(
		rest.CreateWebhookMessage.Compile(query, client.id, client.token),
		body,
		&discordMessage,
		rest.WithCtx(ctx),
	)
	if err != nil {
		return nil, sanitizeWebhookError(err)
	}
	if discordMessage.ID == 0 || discordMessage.ChannelID == 0 {
		return nil, ErrUnconfirmed
	}
	return &PostedMessage{
		ID:        discordMessage.ID.String(),
		ChannelID: discordMessage.ChannelID.String(),
	}, nil
}

func parseWebhookURL(raw string) (snowflake.ID, string, snowflake.ID, bool, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" {
		return 0, "", 0, false, ErrInvalidWebhookURL
	}
	switch strings.ToLower(parsed.Host) {
	case "discord.com", "discordapp.com", "canary.discord.com", "ptb.discord.com":
	default:
		return 0, "", 0, false, ErrInvalidWebhookURL
	}
	parts := webhookPathPattern.FindStringSubmatch(parsed.EscapedPath())
	if len(parts) != 3 {
		return 0, "", 0, false, ErrInvalidWebhookURL
	}
	id, ok := parseSnowflake(parts[1])
	if !ok {
		return 0, "", 0, false, ErrInvalidWebhookURL
	}

	var threadID snowflake.ID
	var components bool
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return 0, "", 0, false, ErrInvalidWebhookURL
	}
	for key, values := range query {
		if len(values) != 1 {
			return 0, "", 0, false, ErrInvalidWebhookURL
		}
		switch key {
		case "thread_id":
			threadID, ok = parseSnowflake(values[0])
			if !ok {
				return 0, "", 0, false, ErrInvalidWebhookURL
			}
		case "wait", "with_components":
			if values[0] != "true" && values[0] != "false" {
				return 0, "", 0, false, ErrInvalidWebhookURL
			}
			if key == "with_components" {
				components = values[0] == "true"
			}
		default:
			return 0, "", 0, false, ErrInvalidWebhookURL
		}
	}
	return id, parts[2], threadID, components, nil
}

func decodeSingleJSONObject(raw []byte) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, validationError("payload must be a single JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	var object map[string]json.RawMessage
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, validationError("payload must be a valid JSON object")
	}
	var trailing json.RawMessage
	if !errors.Is(decoder.Decode(&trailing), io.EOF) {
		return nil, validationError("payload must contain a single JSON object")
	}
	return object, nil
}

func sanitizeWebhookError(err error) error {
	// Discord and transport errors can include the request URL or echoed credentials.
	var restErr *rest.Error
	var netErr net.Error
	switch {
	case errors.As(err, &restErr) && restErr.Response != nil:
		return &APIError{
			StatusCode:  restErr.Response.StatusCode,
			DiscordCode: int(restErr.Code),
		}
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return ErrTimeout
	default:
		return ErrDeliveryFailed
	}
}

func disableRedirects(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}
