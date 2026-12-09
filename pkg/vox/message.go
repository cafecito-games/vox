package vox

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	disgodiscord "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
)

// MentionType identifies a Discord mention class allowed in AllowedMentions.Parse.
type MentionType string

// Supported Discord allowed-mention parse classes.
const (
	MentionRoles    MentionType = "roles"
	MentionUsers    MentionType = "users"
	MentionEveryone MentionType = "everyone"
)

// AllowedMentions controls which mentions in a message actually trigger Discord notifications.
// When nil on a Message or MessageEdit, all mentions are suppressed by default.
type AllowedMentions struct {
	Parse       []MentionType `json:"parse"`
	Roles       []string      `json:"roles,omitempty"`
	Users       []string      `json:"users,omitempty"`
	RepliedUser bool          `json:"replied_user,omitempty"`
}

// Attachment represents a file attached to a Discord message.
type Attachment struct {
	Name        string
	Description string
	Reader      io.Reader
}

// OpenAttachment opens a local file as an Attachment and returns a close function
// that releases the underlying file handle.
func OpenAttachment(path string) (Attachment, func() error, error) {
	file, err := os.Open(path)
	if err != nil {
		return Attachment{}, nil, fmt.Errorf("open attachment %s: %w", path, err)
	}
	return Attachment{
		Name:   filepath.Base(path),
		Reader: file,
	}, file.Close, nil
}

// EmbedAuthor represents the author header of a Discord embed.
type EmbedAuthor struct {
	Name    string `json:"name,omitempty"`
	URL     string `json:"url,omitempty"`
	IconURL string `json:"icon_url,omitempty"`
}

// EmbedFooter represents the footer of a Discord embed.
type EmbedFooter struct {
	Text    string `json:"text,omitempty"`
	IconURL string `json:"icon_url,omitempty"`
}

// EmbedField represents one field inside a Discord embed.
type EmbedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitempty"`
}

// Embed represents a Discord rich embed.
type Embed struct {
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	URL         string       `json:"url,omitempty"`
	Timestamp   *time.Time   `json:"timestamp,omitempty"`
	Color       int          `json:"color,omitempty"`
	Author      *EmbedAuthor `json:"author,omitempty"`
	Footer      *EmbedFooter `json:"footer,omitempty"`
	ImageURL    string       `json:"image_url,omitempty"`
	Thumbnail   string       `json:"thumbnail_url,omitempty"`
	Fields      []EmbedField `json:"fields,omitempty"`
}

// EmbedOptions controls embed preprocessing before validation and delivery.
type EmbedOptions struct {
	// Truncate clips overlong embed text, field counts, and embed counts to Discord's limits with an ellipsis.
	Truncate bool
	// EscapeFields escapes Discord markdown and link-injection characters in embed text
	// (title, description, author name, footer text, and field names and values).
	// URL fields are left unescaped.
	EscapeFields bool
}

// Message describes a Discord message sent via either WebhookClient or BotClient.
type Message struct {
	Content          string
	Embeds           []Embed
	Attachments      []Attachment
	AllowedMentions  *AllowedMentions
	EmbedOptions     *EmbedOptions
	ThreadID         string
	ReplyToMessageID string
	TTS              bool
}

// MessageEdit describes fields to update on an existing bot-authored Discord message.
// Nil pointer fields are left unchanged on Discord; a non-nil empty slice clears embeds.
type MessageEdit struct {
	Content         *string
	Embeds          *[]Embed
	AllowedMentions *AllowedMentions
	EmbedOptions    *EmbedOptions
}

// PostedMessage identifies a message confirmed by Discord.
type PostedMessage struct {
	ID        string
	ChannelID string
	JumpURL   string
}

func parseSnowflake(value string) (snowflake.ID, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false
	}
	id, err := snowflake.Parse(trimmed)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

func validateAttachments(attachments []Attachment) ([]*disgodiscord.File, error) {
	if len(attachments) == 0 {
		return nil, nil
	}
	files := make([]*disgodiscord.File, 0, len(attachments))
	for index, attachment := range attachments {
		if strings.TrimSpace(attachment.Name) == "" {
			return nil, validationError("attachment %d must have a non-empty name", index+1)
		}
		if strings.ContainsAny(attachment.Name, "\"\\\r\n") {
			return nil, validationError("attachment %d file name must be a valid multipart filename", index+1)
		}
		if attachment.Reader == nil {
			return nil, validationError("attachment %d must have a non-nil reader", index+1)
		}
		files = append(files, disgodiscord.NewFile(attachment.Name, attachment.Description, attachment.Reader))
	}
	return files, nil
}

func toDisgoAllowedMentions(allowed *AllowedMentions) (*disgodiscord.AllowedMentions, error) {
	if allowed == nil {
		return &disgodiscord.AllowedMentions{
			Parse: []disgodiscord.AllowedMentionType{},
		}, nil
	}

	result := &disgodiscord.AllowedMentions{
		Parse:       make([]disgodiscord.AllowedMentionType, 0, len(allowed.Parse)),
		RepliedUser: allowed.RepliedUser,
	}
	for _, mentionType := range allowed.Parse {
		switch mentionType {
		case MentionRoles:
			result.Parse = append(result.Parse, disgodiscord.AllowedMentionTypeRoles)
		case MentionUsers:
			result.Parse = append(result.Parse, disgodiscord.AllowedMentionTypeUsers)
		case MentionEveryone:
			result.Parse = append(result.Parse, disgodiscord.AllowedMentionTypeEveryone)
		default:
			return nil, validationError("unsupported allowed mention type %q", mentionType)
		}
	}
	if len(allowed.Roles) > 0 {
		result.Roles = make([]snowflake.ID, 0, len(allowed.Roles))
		for _, rawRoleID := range allowed.Roles {
			roleID, ok := parseSnowflake(rawRoleID)
			if !ok {
				return nil, validationError("invalid role ID %q in allowed mentions", rawRoleID)
			}
			result.Roles = append(result.Roles, roleID)
		}
	}
	if len(allowed.Users) > 0 {
		result.Users = make([]snowflake.ID, 0, len(allowed.Users))
		for _, rawUserID := range allowed.Users {
			userID, ok := parseSnowflake(rawUserID)
			if !ok {
				return nil, validationError("invalid user ID %q in allowed mentions", rawUserID)
			}
			result.Users = append(result.Users, userID)
		}
	}
	return result, nil
}

func resolveEmbedOptions(override *EmbedOptions, defaults EmbedOptions) EmbedOptions {
	if override != nil {
		return *override
	}
	return defaults
}
