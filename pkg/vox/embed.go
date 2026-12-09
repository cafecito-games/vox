package vox

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	disgodiscord "github.com/disgoorg/disgo/discord"
)

// Documented Discord embed limits (measured in Unicode characters).
const (
	MaxEmbedsPerMessage       = 10
	MaxEmbedTitleLength       = 256
	MaxEmbedDescriptionLength = 4096
	MaxEmbedFieldCount        = 25
	MaxEmbedFieldNameLength   = 256
	MaxEmbedFieldValueLength  = 1024
	MaxEmbedFooterTextLength  = 2048
	MaxEmbedAuthorNameLength  = 256
	MaxEmbedTotalCharacters   = 6000
)

// ParseHexColor converts a hex RGB string ("5865F2" or "#5865F2") into a Discord color integer.
func ParseHexColor(raw string) (int, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if cleaned == "" {
		return 0, validationError("empty color value (use hex like 5865F2)")
	}
	parsed, err := strconv.ParseInt(cleaned, 16, 32)
	if err != nil || parsed < 0 || parsed > 0xFFFFFF {
		return 0, validationError("invalid color %q (use hex like ff0000)", raw)
	}
	return int(parsed), nil
}

// EscapeMarkdown escapes Discord markdown formatting and link-injection characters
// in untrusted text so values render literally inside embeds.
func EscapeMarkdown(text string) string {
	if text == "" {
		return ""
	}
	var builder strings.Builder
	builder.Grow(len(text))
	for _, r := range text {
		switch r {
		case '\\', '*', '_', '`', '~', '|', '>', '<', '[', ']', '(', ')', '#':
			builder.WriteByte('\\')
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

// EmbedCharacterCount returns the total number of characters counted by Discord
// toward the 6000-character embed text limit for a single embed.
func EmbedCharacterCount(embed Embed) int {
	total := utf8.RuneCountInString(embed.Title) + utf8.RuneCountInString(embed.Description)
	if embed.Footer != nil {
		total += utf8.RuneCountInString(embed.Footer.Text)
	}
	if embed.Author != nil {
		total += utf8.RuneCountInString(embed.Author.Name)
	}
	for _, field := range embed.Fields {
		total += utf8.RuneCountInString(field.Name) + utf8.RuneCountInString(field.Value)
	}
	return total
}

// ValidateEmbed verifies that one embed satisfies Discord's documented limits.
func ValidateEmbed(embed Embed) error {
	return ValidateEmbeds([]Embed{embed})
}

// ValidateEmbeds verifies that a slice of embeds satisfies Discord's documented
// per-embed and per-message limits.
func ValidateEmbeds(embeds []Embed) error {
	if len(embeds) > MaxEmbedsPerMessage {
		return validationError("message has %d embeds (limit %d)", len(embeds), MaxEmbedsPerMessage)
	}
	totalCharacters := 0
	for embedIndex, embed := range embeds {
		label := "embed"
		if len(embeds) > 1 {
			label = fmt.Sprintf("embed %d", embedIndex+1)
		}
		if embed.Color < 0 || embed.Color > 0xFFFFFF {
			return validationError("%s color %d is out of range (0x000000-0xFFFFFF)", label, embed.Color)
		}
		if titleLength := utf8.RuneCountInString(embed.Title); titleLength > MaxEmbedTitleLength {
			return validationError("%s title is %d characters (limit %d)", label, titleLength, MaxEmbedTitleLength)
		}
		if descriptionLength := utf8.RuneCountInString(embed.Description); descriptionLength > MaxEmbedDescriptionLength {
			return validationError("%s description is %d characters (limit %d)", label, descriptionLength, MaxEmbedDescriptionLength)
		}
		if embed.Footer != nil {
			if footerLength := utf8.RuneCountInString(embed.Footer.Text); footerLength > MaxEmbedFooterTextLength {
				return validationError("%s footer text is %d characters (limit %d)", label, footerLength, MaxEmbedFooterTextLength)
			}
		}
		if embed.Author != nil {
			if authorLength := utf8.RuneCountInString(embed.Author.Name); authorLength > MaxEmbedAuthorNameLength {
				return validationError("%s author name is %d characters (limit %d)", label, authorLength, MaxEmbedAuthorNameLength)
			}
		}
		if len(embed.Fields) > MaxEmbedFieldCount {
			return validationError("%s has %d fields (limit %d)", label, len(embed.Fields), MaxEmbedFieldCount)
		}
		for fieldIndex, field := range embed.Fields {
			fieldNumber := fieldIndex + 1
			if nameLength := utf8.RuneCountInString(field.Name); nameLength > MaxEmbedFieldNameLength {
				return validationError(
					"%s field %d %q name is %d characters (limit %d)",
					label, fieldNumber, truncateRunes(field.Name, 32), nameLength, MaxEmbedFieldNameLength,
				)
			}
			if valueLength := utf8.RuneCountInString(field.Value); valueLength > MaxEmbedFieldValueLength {
				return validationError(
					"%s field %d %q value is %d characters (limit %d)",
					label, fieldNumber, field.Name, valueLength, MaxEmbedFieldValueLength,
				)
			}
		}
		totalCharacters += EmbedCharacterCount(embed)
	}
	if totalCharacters > MaxEmbedTotalCharacters {
		if len(embeds) == 1 {
			return validationError("embed total text is %d characters (limit %d)", totalCharacters, MaxEmbedTotalCharacters)
		}
		return validationError("embeds total text is %d characters across %d embeds (limit %d)", totalCharacters, len(embeds), MaxEmbedTotalCharacters)
	}
	return nil
}

// TruncateEmbeds returns a copy of embeds clipped to satisfy every Discord embed limit.
func TruncateEmbeds(embeds []Embed) []Embed {
	if len(embeds) == 0 {
		return nil
	}
	count := min(len(embeds), MaxEmbedsPerMessage)
	result := make([]Embed, count)
	totalCharacters := 0

	for index, embed := range embeds[:count] {
		embed.Title = truncateRunes(embed.Title, MaxEmbedTitleLength)
		embed.Description = truncateRunes(embed.Description, MaxEmbedDescriptionLength)
		if embed.Footer != nil {
			footerCopy := *embed.Footer
			footerCopy.Text = truncateRunes(footerCopy.Text, MaxEmbedFooterTextLength)
			embed.Footer = &footerCopy
		}
		if embed.Author != nil {
			authorCopy := *embed.Author
			authorCopy.Name = truncateRunes(authorCopy.Name, MaxEmbedAuthorNameLength)
			embed.Author = &authorCopy
		}
		if embed.Timestamp != nil {
			timestampCopy := *embed.Timestamp
			embed.Timestamp = &timestampCopy
		}
		if len(embed.Fields) > 0 {
			fieldCount := min(len(embed.Fields), MaxEmbedFieldCount)
			fields := make([]EmbedField, fieldCount)
			for fieldIndex, field := range embed.Fields[:fieldCount] {
				field.Name = truncateRunes(field.Name, MaxEmbedFieldNameLength)
				field.Value = truncateRunes(field.Value, MaxEmbedFieldValueLength)
				fields[fieldIndex] = field
			}
			embed.Fields = fields
		}
		result[index] = embed
		totalCharacters += EmbedCharacterCount(embed)
	}

	excess := totalCharacters - MaxEmbedTotalCharacters
	if excess <= 0 {
		return result
	}

	// Trim fields first, working backward through embeds and fields so the most
	// prominent summary fields stay intact while keeping non-empty field values.
	for embedIndex := len(result) - 1; embedIndex >= 0 && excess > 0; embedIndex-- {
		fields := result[embedIndex].Fields
		for len(fields) > 0 && excess > 0 {
			lastIndex := len(fields) - 1
			nameLength := utf8.RuneCountInString(fields[lastIndex].Name)
			valueLength := utf8.RuneCountInString(fields[lastIndex].Value)
			if valueLength-excess >= 1 {
				fields[lastIndex].Value = truncateRunes(fields[lastIndex].Value, valueLength-excess)
				excess = 0
				break
			}
			excess -= nameLength + valueLength
			fields = fields[:lastIndex]
		}
		result[embedIndex].Fields = fields
	}

	trimText := func(text string) string {
		if excess <= 0 || text == "" {
			return text
		}
		length := utf8.RuneCountInString(text)
		if length <= excess {
			excess -= length
			return ""
		}
		target := length - excess
		excess = 0
		return truncateRunes(text, target)
	}

	for embedIndex := len(result) - 1; embedIndex >= 0 && excess > 0; embedIndex-- {
		result[embedIndex].Description = trimText(result[embedIndex].Description)
	}
	for embedIndex := len(result) - 1; embedIndex >= 0 && excess > 0; embedIndex-- {
		if result[embedIndex].Footer != nil {
			result[embedIndex].Footer.Text = trimText(result[embedIndex].Footer.Text)
		}
	}
	for embedIndex := len(result) - 1; embedIndex >= 0 && excess > 0; embedIndex-- {
		result[embedIndex].Title = trimText(result[embedIndex].Title)
	}
	for embedIndex := len(result) - 1; embedIndex >= 0 && excess > 0; embedIndex-- {
		if result[embedIndex].Author != nil {
			result[embedIndex].Author.Name = trimText(result[embedIndex].Author.Name)
		}
	}

	return result
}

func prepareDisgoEmbeds(embeds []Embed, options EmbedOptions) ([]disgodiscord.Embed, error) {
	if len(embeds) == 0 {
		return nil, nil
	}
	processed := make([]Embed, len(embeds))
	for index, embed := range embeds {
		embedCopy := embed
		if options.EscapeFields {
			embedCopy.Title = EscapeMarkdown(embedCopy.Title)
			embedCopy.Description = EscapeMarkdown(embedCopy.Description)
			if embed.Author != nil {
				authorCopy := *embed.Author
				authorCopy.Name = EscapeMarkdown(authorCopy.Name)
				embedCopy.Author = &authorCopy
			}
			if embed.Footer != nil {
				footerCopy := *embed.Footer
				footerCopy.Text = EscapeMarkdown(footerCopy.Text)
				embedCopy.Footer = &footerCopy
			}
		}
		if len(embed.Fields) > 0 {
			fields := make([]EmbedField, len(embed.Fields))
			for fieldIndex, field := range embed.Fields {
				if options.EscapeFields {
					field.Name = EscapeMarkdown(field.Name)
					field.Value = EscapeMarkdown(field.Value)
				}
				fields[fieldIndex] = field
			}
			embedCopy.Fields = fields
		}
		processed[index] = embedCopy
	}
	if options.Truncate {
		processed = TruncateEmbeds(processed)
	}
	if err := ValidateEmbeds(processed); err != nil {
		return nil, err
	}

	converted := make([]disgodiscord.Embed, len(processed))
	for index, embed := range processed {
		converted[index] = toDisgoEmbed(embed)
	}
	return converted, nil
}

func toDisgoEmbed(embed Embed) disgodiscord.Embed {
	result := disgodiscord.Embed{
		Title:       embed.Title,
		Description: embed.Description,
		URL:         embed.URL,
		Color:       embed.Color,
	}
	if embed.Timestamp != nil {
		timestamp := embed.Timestamp.UTC()
		result.Timestamp = &timestamp
	}
	if embed.Author != nil && (embed.Author.Name != "" || embed.Author.URL != "" || embed.Author.IconURL != "") {
		result.Author = &disgodiscord.EmbedAuthor{
			Name:    embed.Author.Name,
			URL:     embed.Author.URL,
			IconURL: embed.Author.IconURL,
		}
	}
	if embed.Footer != nil && (embed.Footer.Text != "" || embed.Footer.IconURL != "") {
		result.Footer = &disgodiscord.EmbedFooter{
			Text:    embed.Footer.Text,
			IconURL: embed.Footer.IconURL,
		}
	}
	if embed.ImageURL != "" {
		result.Image = &disgodiscord.EmbedResource{URL: embed.ImageURL}
	}
	if embed.Thumbnail != "" {
		result.Thumbnail = &disgodiscord.EmbedResource{URL: embed.Thumbnail}
	}
	if len(embed.Fields) > 0 {
		result.Fields = make([]disgodiscord.EmbedField, len(embed.Fields))
		for fieldIndex, field := range embed.Fields {
			inline := field.Inline
			result.Fields[fieldIndex] = disgodiscord.EmbedField{
				Name:   field.Name,
				Value:  field.Value,
				Inline: &inline,
			}
		}
	}
	return result
}

func prepareRawPayloadEmbeds(payload map[string]json.RawMessage, options EmbedOptions) error {
	rawEmbeds, ok := payload["embeds"]
	if !ok || len(rawEmbeds) == 0 || strings.TrimSpace(string(rawEmbeds)) == "null" {
		return nil
	}
	var rawList []map[string]any
	if err := json.Unmarshal(rawEmbeds, &rawList); err != nil {
		return validationError("payload embeds must be a JSON array of embed objects")
	}
	if len(rawList) == 0 {
		return nil
	}

	embeds := make([]Embed, len(rawList))
	modified := false

	for embedIndex, rawEmbed := range rawList {
		if rawEmbed == nil {
			return validationError("embed %d must be a JSON object", embedIndex+1)
		}
		var embed Embed
		if title, exists := rawEmbed["title"].(string); exists {
			if options.EscapeFields {
				escapedTitle := EscapeMarkdown(title)
				if escapedTitle != title {
					rawEmbed["title"] = escapedTitle
					modified = true
				}
				title = escapedTitle
			}
			embed.Title = title
		}
		if description, exists := rawEmbed["description"].(string); exists {
			if options.EscapeFields {
				escapedDescription := EscapeMarkdown(description)
				if escapedDescription != description {
					rawEmbed["description"] = escapedDescription
					modified = true
				}
				description = escapedDescription
			}
			embed.Description = description
		}
		if rawFooter, exists := rawEmbed["footer"].(map[string]any); exists {
			if text, hasText := rawFooter["text"].(string); hasText {
				if options.EscapeFields {
					escapedText := EscapeMarkdown(text)
					if escapedText != text {
						rawFooter["text"] = escapedText
						modified = true
					}
					text = escapedText
				}
				embed.Footer = &EmbedFooter{Text: text}
			}
		}
		if rawAuthor, exists := rawEmbed["author"].(map[string]any); exists {
			if name, hasName := rawAuthor["name"].(string); hasName {
				if options.EscapeFields {
					escapedName := EscapeMarkdown(name)
					if escapedName != name {
						rawAuthor["name"] = escapedName
						modified = true
					}
					name = escapedName
				}
				embed.Author = &EmbedAuthor{Name: name}
			}
		}
		if rawFieldsValue, exists := rawEmbed["fields"]; exists && rawFieldsValue != nil {
			rawFields, isSlice := rawFieldsValue.([]any)
			if !isSlice {
				return validationError("embed %d fields must be a JSON array", embedIndex+1)
			}
			embed.Fields = make([]EmbedField, 0, len(rawFields))
			for fieldIndex, item := range rawFields {
				rawField, isMap := item.(map[string]any)
				if !isMap {
					return validationError("embed %d field %d must be a JSON object", embedIndex+1, fieldIndex+1)
				}
				name, _ := rawField["name"].(string)
				value, _ := rawField["value"].(string)
				if options.EscapeFields {
					escapedName := EscapeMarkdown(name)
					escapedValue := EscapeMarkdown(value)
					if escapedName != name || escapedValue != value {
						rawField["name"] = escapedName
						rawField["value"] = escapedValue
						modified = true
					}
					name = escapedName
					value = escapedValue
				}
				embed.Fields = append(embed.Fields, EmbedField{
					Name:  name,
					Value: value,
				})
			}
		}
		embeds[embedIndex] = embed
	}

	if options.Truncate {
		embeds = TruncateEmbeds(embeds)
		if len(rawList) > len(embeds) {
			rawList = rawList[:len(embeds)]
		}
		for embedIndex, embed := range embeds {
			rawEmbed := rawList[embedIndex]
			if _, exists := rawEmbed["title"].(string); exists {
				rawEmbed["title"] = embed.Title
			}
			if _, exists := rawEmbed["description"].(string); exists {
				rawEmbed["description"] = embed.Description
			}
			if rawFooter, exists := rawEmbed["footer"].(map[string]any); exists && embed.Footer != nil {
				if _, hasText := rawFooter["text"].(string); hasText {
					rawFooter["text"] = embed.Footer.Text
				}
			}
			if rawAuthor, exists := rawEmbed["author"].(map[string]any); exists && embed.Author != nil {
				if _, hasName := rawAuthor["name"].(string); hasName {
					rawAuthor["name"] = embed.Author.Name
				}
			}
			if rawFieldsValue, exists := rawEmbed["fields"]; exists && rawFieldsValue != nil {
				rawFields := rawFieldsValue.([]any)
				if len(rawFields) > len(embed.Fields) {
					rawFields = rawFields[:len(embed.Fields)]
				}
				for fieldIndex, field := range embed.Fields {
					rawField := rawFields[fieldIndex].(map[string]any)
					rawField["name"] = field.Name
					rawField["value"] = field.Value
				}
				rawEmbed["fields"] = rawFields
			}
		}
		modified = true
	}

	if err := ValidateEmbeds(embeds); err != nil {
		return err
	}

	if modified {
		encoded, err := json.Marshal(rawList)
		if err != nil {
			return fmt.Errorf("encode prepared embeds: %w", err)
		}
		payload["embeds"] = encoded
	}
	return nil
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	if limit == 1 {
		return "…"
	}
	runes := []rune(value)
	return string(runes[:limit-1]) + "…"
}
