package main

import (
	"github.com/rock-lab/fedlite/internal/affect"
	"regexp"
	"strings"
)

// speechParagraphs returns speakable lines, ignoring an unfinished final line.
func speechParagraphs(raw string, final bool) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	if !final {
		last := strings.LastIndexByte(raw, '\n')
		if last < 0 {
			return nil
		}
		raw = raw[:last+1]
	}
	var parts []string
	for line := range strings.SplitSeq(cleanSpeechText(raw), "\n") {
		if clean := strings.Join(strings.Fields(line), " "); clean != "" {
			parts = append(parts, clean)
		}
	}
	return parts
}

var speechImage = regexp.MustCompile(`\[(?:ImageBase64|Attached Image):[^\]]+(?:\]|$)`)

var speechCode = regexp.MustCompile("(?s)```.*?(?:```|$)|~~~.*?(?:~~~|$)")
var speechLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
var speechURL = regexp.MustCompile(`https?://[^\s]+|data:[^\s]+\x60?`)
var speechEmDashes = regexp.MustCompile(`—+`)

func cleanSpeechText(raw string) string {
	raw = affect.StripAffectTags(raw)
	raw = speechCode.ReplaceAllString(raw, " ")
	raw = speechImage.ReplaceAllString(raw, " ")
	raw = speechLink.ReplaceAllString(raw, "$1")
	raw = speechURL.ReplaceAllString(raw, " ")
	raw = strings.NewReplacer("**", "", "__", "", "`", "", "##", "").Replace(raw)
	raw = speechEmDashes.ReplaceAllString(raw, " ${0} ")
	return raw
}
