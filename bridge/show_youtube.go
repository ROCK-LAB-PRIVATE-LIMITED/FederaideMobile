package main

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const mobileYouTubeTool = "show_youtube"

var youtubeVideoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

type youtubeVideoArgs struct {
	URL string `json:"url" jsonschema:"URL of a YouTube video, Short, or live stream."`
}

func youtubeVideoID(raw string) (string, error) {
	const invalid = "provide a YouTube URL pointing to a single video"
	link, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (link.Scheme != "https" && link.Scheme != "http") || link.User != nil || link.Port() != "" {
		return "", errors.New(invalid)
	}
	path := strings.Split(strings.Trim(link.Path, "/"), "/")
	var id string
	switch strings.ToLower(link.Hostname()) {
	case "youtu.be":
		if len(path) == 1 {
			id = path[0]
		}
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		switch {
		case len(path) == 1 && path[0] == "watch":
			id = link.Query().Get("v")
		case len(path) == 2 && (path[0] == "shorts" || path[0] == "live" || path[0] == "embed"):
			id = path[1]
		}
	case "www.youtube-nocookie.com", "youtube-nocookie.com":
		if len(path) == 2 && path[0] == "embed" {
			id = path[1]
		}
	}
	if !youtubeVideoIDPattern.MatchString(id) {
		return "", errors.New(invalid)
	}
	return id, nil
}

func registerMobileYouTubeTool(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name: mobileYouTubeTool, Title: "Show YouTube",
		Description: "Share a YouTube video in the conversation. The conversation offers YouTube's embedded player when available and a link to the original video.",
	}, func(_ context.Context, _ *sdk.CallToolRequest, args youtubeVideoArgs) (*sdk.CallToolResult, any, error) {
		id, err := youtubeVideoID(args.URL)
		if err != nil {
			return nil, nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "[YouTube Video: " + id + "]"}}}, nil, nil
	})
}
