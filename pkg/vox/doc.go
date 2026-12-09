// Package vox provides a Go client library for posting messages to Discord
// using either an incoming webhook URL or an HTTP-only bot token REST client.
//
// Both clients apply safe defaults: mentions are suppressed unless explicitly
// allowed, embeds are validated against Discord's documented limits before
// sending (with optional truncation and markdown escaping), and webhook
// credentials are never included in logs or returned errors.
package vox
