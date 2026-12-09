package vox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"

	disgodiscord "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
)

type botConfig struct {
	logger       *slog.Logger
	httpClient   *http.Client
	embedOptions EmbedOptions
}

// BotOption configures a BotClient.
type BotOption func(*botConfig)

// WithLogger sets the structured logger used by the underlying REST client.
func WithLogger(logger *slog.Logger) BotOption {
	return func(config *botConfig) {
		config.logger = logger
	}
}

// WithHTTPClient sets a custom HTTP client for bot REST requests.
func WithHTTPClient(httpClient *http.Client) BotOption {
	return func(config *botConfig) {
		config.httpClient = httpClient
	}
}

// WithEmbedOptions sets default embed preprocessing options (truncation and
// markdown escaping) for messages sent or edited by the BotClient.
func WithEmbedOptions(embedOptions EmbedOptions) BotOption {
	return func(config *botConfig) {
		config.embedOptions = embedOptions
	}
}

// BotClient posts, edits, and deletes Discord messages over HTTP-only REST
// using a bot token without opening a Gateway session.
type BotClient struct {
	restClient   rest.Rest
	embedOptions EmbedOptions
}

// NewBotClient constructs an HTTP-only Discord REST client for a bot token.
func NewBotClient(token string, options ...BotOption) (*BotClient, error) {
	trimmedToken := strings.TrimSpace(token)
	if trimmedToken == "" {
		return nil, validationError("bot token must not be empty")
	}

	var config botConfig
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}

	logger := config.logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	restOptions := []rest.ClientConfigOpt{
		rest.WithLogger(logger),
		rest.WithRateLimiterConfigOpts(rest.WithRateLimiterLogger(logger)),
	}
	if config.httpClient != nil {
		restOptions = append(restOptions, rest.WithHTTPClient(config.httpClient))
	}

	client := rest.New(rest.NewClient(trimmedToken, restOptions...))
	return &BotClient{
		restClient:   client,
		embedOptions: config.embedOptions,
	}, nil
}

// Close releases underlying HTTP and rate-limiter resources.
func (client *BotClient) Close(ctx context.Context) {
	if client == nil || client.restClient == nil {
		return
	}
	client.restClient.Close(ctx)
}

// SendMessage posts a message to a Discord channel or thread identified by its
// snowflake ID or case-insensitive name (with or without a leading "#").
func (client *BotClient) SendMessage(ctx context.Context, channel string, message Message) (*PostedMessage, error) {
	if client == nil || client.restClient == nil {
		return nil, validationError("bot client is nil")
	}
	if strings.TrimSpace(message.ThreadID) != "" {
		return nil, validationError("ThreadID is only for webhooks; pass the thread ID as the channel argument")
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
		return nil, validationError("provide content, embeds, or attachments to send")
	}

	create := disgodiscord.MessageCreate{
		Content:         message.Content,
		TTS:             message.TTS,
		Embeds:          embeds,
		Files:           files,
		AllowedMentions: allowedMentions,
	}
	if strings.TrimSpace(message.ReplyToMessageID) != "" {
		replyID, ok := parseSnowflake(message.ReplyToMessageID)
		if !ok {
			return nil, validationError("invalid reply message ID %q", message.ReplyToMessageID)
		}
		create.MessageReference = &disgodiscord.MessageReference{MessageID: &replyID}
	}

	channelID, err := client.resolveChannelID(ctx, channel)
	if err != nil {
		return nil, err
	}

	discordMessage, err := client.restClient.CreateMessage(channelID, create, rest.WithCtx(ctx))
	if err != nil {
		return nil, mapBotError(err)
	}
	return postedMessageFromDiscord(discordMessage), nil
}

// EditMessage updates an existing bot-authored message in the given channel or thread.
func (client *BotClient) EditMessage(ctx context.Context, channel, messageID string, edit MessageEdit) (*PostedMessage, error) {
	if client == nil || client.restClient == nil {
		return nil, validationError("bot client is nil")
	}
	parsedMessageID, ok := parseSnowflake(messageID)
	if !ok {
		return nil, validationError("invalid message ID %q", messageID)
	}
	if edit.Content == nil && edit.Embeds == nil {
		return nil, validationError("provide content or embeds to edit")
	}

	allowedMentions, err := toDisgoAllowedMentions(edit.AllowedMentions)
	if err != nil {
		return nil, err
	}

	update := disgodiscord.MessageUpdate{
		Content:         edit.Content,
		AllowedMentions: allowedMentions,
	}
	if edit.Embeds != nil {
		embedOptions := resolveEmbedOptions(edit.EmbedOptions, client.embedOptions)
		if len(*edit.Embeds) == 0 {
			emptyEmbeds := []disgodiscord.Embed{}
			update.Embeds = &emptyEmbeds
		} else {
			embeds, err := prepareDisgoEmbeds(*edit.Embeds, embedOptions)
			if err != nil {
				return nil, err
			}
			update.Embeds = &embeds
		}
	}

	channelID, err := client.resolveChannelID(ctx, channel)
	if err != nil {
		return nil, err
	}

	discordMessage, err := client.restClient.UpdateMessage(channelID, parsedMessageID, update, rest.WithCtx(ctx))
	if err != nil {
		return nil, mapBotError(err)
	}
	return postedMessageFromDiscord(discordMessage), nil
}

// DeleteMessage deletes a message from the given channel or thread.
func (client *BotClient) DeleteMessage(ctx context.Context, channel, messageID string) error {
	if client == nil || client.restClient == nil {
		return validationError("bot client is nil")
	}
	parsedMessageID, ok := parseSnowflake(messageID)
	if !ok {
		return validationError("invalid message ID %q", messageID)
	}

	channelID, err := client.resolveChannelID(ctx, channel)
	if err != nil {
		return err
	}

	if err := client.restClient.DeleteMessage(channelID, parsedMessageID, rest.WithCtx(ctx)); err != nil {
		return mapBotError(err)
	}
	return nil
}

func (client *BotClient) resolveChannelID(ctx context.Context, identifier string) (snowflake.ID, error) {
	normalized := strings.TrimPrefix(strings.TrimSpace(identifier), "#")
	if normalized == "" {
		return 0, validationError("channel identifier must not be empty")
	}
	if id, ok := parseSnowflake(normalized); ok {
		return id, nil
	}

	guilds, err := client.fetchAllGuilds(ctx)
	if err != nil {
		return 0, err
	}

	var matches []snowflake.ID
	for _, guild := range guilds {
		channels, err := client.restClient.GetGuildChannels(guild.ID, rest.WithCtx(ctx))
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return 0, mapBotError(err)
			}
			continue
		}
		for _, channel := range channels {
			if strings.EqualFold(channel.Name(), normalized) {
				matches = append(matches, channel.ID())
			}
		}
	}

	switch len(matches) {
	case 0:
		return 0, fmt.Errorf("%w: channel %q", ErrNotFound, identifier)
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, len(matches))
		for index, id := range matches {
			ids[index] = id.String()
		}
		return 0, validationError("channel %q is ambiguous across guilds (matching IDs: %s)", identifier, strings.Join(ids, ", "))
	}
}

func (client *BotClient) fetchAllGuilds(ctx context.Context) ([]disgodiscord.OAuth2Guild, error) {
	maxConcurrency := 1
	gatewayBot, err := client.restClient.GetGatewayBot(rest.WithCtx(ctx))
	if err != nil {
		return nil, mapBotError(err)
	}
	if gatewayBot != nil && gatewayBot.SessionStartLimit.MaxConcurrency > 1 {
		maxConcurrency = gatewayBot.SessionStartLimit.MaxConcurrency
	}

	var all []disgodiscord.OAuth2Guild
	seen := make(map[snowflake.ID]struct{})
	for shard := range maxConcurrency {
		var after snowflake.ID
		for {
			batch, err := client.restClient.GetCurrentUserGuilds("", 0, after, 200, shard, true, rest.WithCtx(ctx))
			if err != nil {
				return nil, mapBotError(err)
			}
			if len(batch) == 0 {
				break
			}
			for _, guild := range batch {
				if _, exists := seen[guild.ID]; exists {
					continue
				}
				seen[guild.ID] = struct{}{}
				all = append(all, guild)
			}
			if len(batch) < 200 {
				break
			}
			after = batch[len(batch)-1].ID
		}
	}
	return all, nil
}

func postedMessageFromDiscord(discordMessage *disgodiscord.Message) *PostedMessage {
	if discordMessage == nil {
		return &PostedMessage{}
	}
	return &PostedMessage{
		ID:        discordMessage.ID.String(),
		ChannelID: discordMessage.ChannelID.String(),
		JumpURL:   discordMessage.JumpURL(),
	}
}

func mapBotError(err error) error {
	if err == nil {
		return nil
	}
	var restErr *rest.Error
	var netErr net.Error
	switch {
	case errors.As(err, &restErr) && restErr.Response != nil:
		return &APIError{
			StatusCode:  restErr.Response.StatusCode,
			DiscordCode: int(restErr.Code),
			Message:     restErr.Message,
		}
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return ErrTimeout
	default:
		return fmt.Errorf("%w: %w", ErrDeliveryFailed, err)
	}
}
