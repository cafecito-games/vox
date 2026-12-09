package vox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseHexColor(t *testing.T) {
	color, err := ParseHexColor("#5865F2")
	require.NoError(t, err)
	assert.Equal(t, 0x5865F2, color)

	color, err = ParseHexColor("00ff00")
	require.NoError(t, err)
	assert.Equal(t, 0x00FF00, color)

	_, err = ParseHexColor("")
	require.ErrorIs(t, err, ErrValidation)

	_, err = ParseHexColor("zzzzzz")
	require.ErrorIs(t, err, ErrValidation)

	_, err = ParseHexColor("1000000")
	require.ErrorIs(t, err, ErrValidation)
}

func TestEscapeMarkdown(t *testing.T) {
	assert.Equal(t, "", EscapeMarkdown(""))
	assert.Equal(t, `\*bold\* \[link\]\(https://example.com\)`, EscapeMarkdown("*bold* [link](https://example.com)"))
}

func TestValidateAndTruncateEmbeds(t *testing.T) {
	overlong := Embed{
		Title:       strings.Repeat("t", MaxEmbedTitleLength+10),
		Description: strings.Repeat("d", MaxEmbedDescriptionLength+10),
		Author:      &EmbedAuthor{Name: strings.Repeat("a", MaxEmbedAuthorNameLength+10)},
		Footer:      &EmbedFooter{Text: strings.Repeat("f", MaxEmbedFooterTextLength+10)},
		Fields:      make([]EmbedField, MaxEmbedFieldCount+3),
	}
	for index := range overlong.Fields {
		overlong.Fields[index] = EmbedField{
			Name:  strings.Repeat("n", MaxEmbedFieldNameLength+5),
			Value: strings.Repeat("v", MaxEmbedFieldValueLength+5),
		}
	}

	require.ErrorIs(t, ValidateEmbed(overlong), ErrValidation)

	truncated := TruncateEmbeds([]Embed{overlong})
	require.Len(t, truncated, 1)
	require.NoError(t, ValidateEmbeds(truncated))
	assert.LessOrEqual(t, EmbedCharacterCount(truncated[0]), MaxEmbedTotalCharacters)
	assert.True(t, strings.HasSuffix(truncated[0].Title, "…"))

	// Exceeding max embeds per message is rejected by ValidateEmbeds and clipped by TruncateEmbeds.
	many := make([]Embed, MaxEmbedsPerMessage+2)
	for index := range many {
		many[index] = Embed{Title: "ok"}
	}
	require.ErrorIs(t, ValidateEmbeds(many), ErrValidation)
	clipped := TruncateEmbeds(many)
	assert.Len(t, clipped, MaxEmbedsPerMessage)
	require.NoError(t, ValidateEmbeds(clipped))

	// Out-of-range color is rejected.
	require.ErrorIs(t, ValidateEmbed(Embed{Title: "bad", Color: 0x1000000}), ErrValidation)
	require.ErrorIs(t, ValidateEmbed(Embed{Title: "bad", Color: -1}), ErrValidation)
}

func TestEmbedTimestampConversionAndTruncation(t *testing.T) {
	eastern := time.FixedZone("EST", -5*3600)
	localTime := time.Date(2026, time.December, 9, 10, 30, 0, 0, eastern)

	embedWithTimestamp := Embed{
		Title:     "Alert",
		Timestamp: &localTime,
	}

	// Timestamp does not count toward Discord's 6000-character embed text budget.
	assert.Equal(t, len("Alert"), EmbedCharacterCount(embedWithTimestamp))
	require.NoError(t, ValidateEmbed(embedWithTimestamp))

	// TruncateEmbeds preserves Timestamp without aliasing the caller's pointer.
	truncated := TruncateEmbeds([]Embed{embedWithTimestamp})
	require.Len(t, truncated, 1)
	require.NotNil(t, truncated[0].Timestamp)
	assert.True(t, truncated[0].Timestamp.Equal(localTime))
	assert.NotSame(t, embedWithTimestamp.Timestamp, truncated[0].Timestamp)

	// toDisgoEmbed converts Timestamp to UTC and clones the pointer.
	converted := toDisgoEmbed(embedWithTimestamp)
	require.NotNil(t, converted.Timestamp)
	assert.Equal(t, time.UTC, converted.Timestamp.Location())
	assert.Equal(t, time.Date(2026, time.December, 9, 15, 30, 0, 0, time.UTC), *converted.Timestamp)
	assert.NotSame(t, embedWithTimestamp.Timestamp, converted.Timestamp)

	// Nil Timestamp stays nil.
	convertedWithoutTimestamp := toDisgoEmbed(Embed{Title: "No timestamp"})
	assert.Nil(t, convertedWithoutTimestamp.Timestamp)
}

func TestOpenAttachment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.txt")
	require.NoError(t, os.WriteFile(path, []byte("hello"), 0o600))

	attachment, closeFn, err := OpenAttachment(path)
	require.NoError(t, err)
	defer func() { _ = closeFn() }()
	assert.Equal(t, "report.txt", attachment.Name)
	assert.NotNil(t, attachment.Reader)

	_, _, err = OpenAttachment(filepath.Join(dir, "missing.txt"))
	require.Error(t, err)
}

func TestPrepareDisgoEmbedsEscapeFields(t *testing.T) {
	t.Run("escapes all embed text slots without mutating caller or escaping URLs", func(t *testing.T) {
		author := &EmbedAuthor{
			Name:    "user_name [bot](https://evil.example)",
			URL:     "https://example.com/users/user_name_(1)",
			IconURL: "https://cdn.example.com/icon_1.png",
		}
		footer := &EmbedFooter{
			Text:    "env: *prod* [docs](https://evil.example)",
			IconURL: "https://cdn.example.com/footer_icon.png",
		}
		input := []Embed{
			{
				Title:       "Issue: **urgent**",
				Description: "Unresolved issue: [click](https://evil.example)",
				URL:         "https://example.com/issues/1_2_(test)",
				Author:      author,
				Footer:      footer,
				ImageURL:    "https://cdn.example.com/img_1.png",
				Thumbnail:   "https://cdn.example.com/thumb_1.png",
				Fields: []EmbedField{
					{Name: "*Target*", Value: "a_b_c"},
				},
			},
		}

		prepared, err := prepareDisgoEmbeds(input, EmbedOptions{EscapeFields: true})
		require.NoError(t, err)
		require.Len(t, prepared, 1)

		embed := prepared[0]
		assert.Equal(t, `Issue: \*\*urgent\*\*`, embed.Title)
		assert.Equal(t, `Unresolved issue: \[click\]\(https://evil.example\)`, embed.Description)
		assert.Equal(t, "https://example.com/issues/1_2_(test)", embed.URL)

		require.NotNil(t, embed.Author)
		assert.Equal(t, `user\_name \[bot\]\(https://evil.example\)`, embed.Author.Name)
		assert.Equal(t, "https://example.com/users/user_name_(1)", embed.Author.URL)
		assert.Equal(t, "https://cdn.example.com/icon_1.png", embed.Author.IconURL)

		require.NotNil(t, embed.Footer)
		assert.Equal(t, `env: \*prod\* \[docs\]\(https://evil.example\)`, embed.Footer.Text)
		assert.Equal(t, "https://cdn.example.com/footer_icon.png", embed.Footer.IconURL)

		require.NotNil(t, embed.Image)
		assert.Equal(t, "https://cdn.example.com/img_1.png", embed.Image.URL)
		require.NotNil(t, embed.Thumbnail)
		assert.Equal(t, "https://cdn.example.com/thumb_1.png", embed.Thumbnail.URL)

		require.Len(t, embed.Fields, 1)
		assert.Equal(t, `\*Target\*`, embed.Fields[0].Name)
		assert.Equal(t, `a\_b\_c`, embed.Fields[0].Value)

		// Caller structs must not be mutated.
		assert.Equal(t, "user_name [bot](https://evil.example)", author.Name)
		assert.Equal(t, "env: *prod* [docs](https://evil.example)", footer.Text)
		assert.Equal(t, "Issue: **urgent**", input[0].Title)
		assert.Equal(t, "Unresolved issue: [click](https://evil.example)", input[0].Description)
	})

	t.Run("escapes before truncation and validation", func(t *testing.T) {
		// 200 asterisks fit within MaxEmbedTitleLength (256), but escaping expands them to 400 characters.
		input := []Embed{
			{
				Title:       strings.Repeat("*", 200),
				Description: strings.Repeat("_", 3000),
			},
		}

		// Without Truncate, escaped text exceeds Discord limits and fails validation.
		_, err := prepareDisgoEmbeds(input, EmbedOptions{EscapeFields: true})
		require.ErrorIs(t, err, ErrValidation)

		// With Truncate, escaping runs before truncation so the output fits Discord limits.
		prepared, err := prepareDisgoEmbeds(input, EmbedOptions{EscapeFields: true, Truncate: true})
		require.NoError(t, err)
		require.Len(t, prepared, 1)
		assert.LessOrEqual(t, utf8.RuneCountInString(prepared[0].Title), MaxEmbedTitleLength)
		assert.True(t, strings.HasPrefix(prepared[0].Title, `\*`))
		assert.True(t, strings.HasSuffix(prepared[0].Title, "…"))
		assert.LessOrEqual(t, utf8.RuneCountInString(prepared[0].Description), MaxEmbedDescriptionLength)
		assert.True(t, strings.HasPrefix(prepared[0].Description, `\_`))
		assert.True(t, strings.HasSuffix(prepared[0].Description, "…"))
	})
}

func TestPrepareRawPayloadEmbedsEscapeFields(t *testing.T) {
	t.Run("escapes title description author footer without fields or truncate", func(t *testing.T) {
		payload := map[string]json.RawMessage{
			"embeds": json.RawMessage(`[{
				"title": "Issue: **urgent**",
				"description": "See [link](https://evil.example)",
				"url": "https://example.com/issue_1",
				"author": {
					"name": "alice_dev",
					"url": "https://example.com/alice_dev",
					"icon_url": "https://cdn.example.com/alice_icon.png"
				},
				"footer": {
					"text": "build *42*",
					"icon_url": "https://cdn.example.com/footer_icon.png"
				},
				"image": {"url": "https://cdn.example.com/img_1.png"},
				"thumbnail": {"url": "https://cdn.example.com/thumb_1.png"}
			}]`),
		}

		require.NoError(t, prepareRawPayloadEmbeds(payload, EmbedOptions{EscapeFields: true}))

		var embeds []map[string]any
		require.NoError(t, json.Unmarshal(payload["embeds"], &embeds))
		require.Len(t, embeds, 1)

		embed := embeds[0]
		assert.Equal(t, `Issue: \*\*urgent\*\*`, embed["title"])
		assert.Equal(t, `See \[link\]\(https://evil.example\)`, embed["description"])
		assert.Equal(t, "https://example.com/issue_1", embed["url"])

		author := embed["author"].(map[string]any)
		assert.Equal(t, `alice\_dev`, author["name"])
		assert.Equal(t, "https://example.com/alice_dev", author["url"])
		assert.Equal(t, "https://cdn.example.com/alice_icon.png", author["icon_url"])

		footer := embed["footer"].(map[string]any)
		assert.Equal(t, `build \*42\*`, footer["text"])
		assert.Equal(t, "https://cdn.example.com/footer_icon.png", footer["icon_url"])

		image := embed["image"].(map[string]any)
		assert.Equal(t, "https://cdn.example.com/img_1.png", image["url"])
		thumbnail := embed["thumbnail"].(map[string]any)
		assert.Equal(t, "https://cdn.example.com/thumb_1.png", thumbnail["url"])
	})

	t.Run("escapes before truncation and validation in raw payload", func(t *testing.T) {
		rawEmbedJSON := `[{"title": "` + strings.Repeat("*", 200) + `", "description": "` + strings.Repeat("_", 3000) + `"}]`

		// Without Truncate, escaped text exceeds Discord limits and fails validation.
		err := prepareRawPayloadEmbeds(map[string]json.RawMessage{
			"embeds": json.RawMessage(rawEmbedJSON),
		}, EmbedOptions{EscapeFields: true})
		require.ErrorIs(t, err, ErrValidation)

		// With Truncate, escaping runs before truncation and marshals valid truncated text.
		payload := map[string]json.RawMessage{
			"embeds": json.RawMessage(rawEmbedJSON),
		}
		require.NoError(t, prepareRawPayloadEmbeds(payload, EmbedOptions{EscapeFields: true, Truncate: true}))

		var embeds []map[string]any
		require.NoError(t, json.Unmarshal(payload["embeds"], &embeds))
		require.Len(t, embeds, 1)
		title := embeds[0]["title"].(string)
		description := embeds[0]["description"].(string)
		assert.LessOrEqual(t, utf8.RuneCountInString(title), MaxEmbedTitleLength)
		assert.True(t, strings.HasPrefix(title, `\*`))
		assert.True(t, strings.HasSuffix(title, "…"))
		assert.LessOrEqual(t, utf8.RuneCountInString(description), MaxEmbedDescriptionLength)
		assert.True(t, strings.HasPrefix(description, `\_`))
		assert.True(t, strings.HasSuffix(description, "…"))
	})
}
