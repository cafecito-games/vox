package vox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
