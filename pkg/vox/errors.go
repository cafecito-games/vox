package vox

import (
	"errors"
	"fmt"
	"net/http"
)

// Sentinel errors returned by vox clients and validation helpers.
var (
	// ErrInvalidWebhookURL indicates that a Discord webhook URL is malformed or uses a disallowed host/scheme.
	ErrInvalidWebhookURL = errors.New("invalid Discord webhook URL")
	// ErrValidation indicates that a caller-supplied message, embed, identifier, or payload failed validation.
	ErrValidation = errors.New("validation error")
	// ErrUnauthorized indicates that Discord rejected the bot token (HTTP 401).
	ErrUnauthorized = errors.New("unauthorized Discord bot token")
	// ErrForbidden indicates that the bot lacks permission for the requested action (HTTP 403).
	ErrForbidden = errors.New("discord permission denied")
	// ErrNotFound indicates that the requested Discord channel, guild, or message could not be found (HTTP 404).
	ErrNotFound = errors.New("discord resource not found")
	// ErrTimeout indicates that Discord did not respond before the request timeout elapsed.
	ErrTimeout = errors.New("discord request timed out")
	// ErrDeliveryFailed indicates that Discord failed to deliver or confirm a message.
	ErrDeliveryFailed = errors.New("discord delivery failed")
	// ErrUnconfirmed indicates that Discord returned a response without a confirmed message and channel ID.
	ErrUnconfirmed = errors.New("discord did not confirm message delivery")
)

// APIError represents an HTTP error response returned by the Discord API.
type APIError struct {
	StatusCode  int
	DiscordCode int
	Message     string
}

// Error implements error.
func (apiError *APIError) Error() string {
	if apiError.Message != "" {
		if apiError.DiscordCode != 0 {
			return fmt.Sprintf("Discord API error (HTTP %d, code %d): %s", apiError.StatusCode, apiError.DiscordCode, apiError.Message)
		}
		return fmt.Sprintf("Discord API error (HTTP %d): %s", apiError.StatusCode, apiError.Message)
	}
	if apiError.DiscordCode != 0 {
		return fmt.Sprintf("Discord API error (HTTP %d, code %d)", apiError.StatusCode, apiError.DiscordCode)
	}
	return fmt.Sprintf("Discord API error (HTTP %d)", apiError.StatusCode)
}

// Unwrap maps HTTP status codes onto matching sentinel errors so callers can
// check common failure classes with errors.Is.
func (apiError *APIError) Unwrap() error {
	switch apiError.StatusCode {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return ErrDeliveryFailed
	}
}

func validationError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}
