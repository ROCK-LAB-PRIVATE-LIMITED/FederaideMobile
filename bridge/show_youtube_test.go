package main

import (
	"context"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestYouTubeVideoID(t *testing.T) {
	const id = "7MFKy7DJsCY"
	for _, link := range []string{
		"https://www.youtube.com/watch?v=" + id + "&t=15",
		"https://youtu.be/" + id + "?si=123",
		"https://m.youtube.com/shorts/" + id,
		"https://youtube.com/live/" + id,
		"https://www.youtube-nocookie.com/embed/" + id,
	} {
		if got, err := youtubeVideoID(link); err != nil || got != id {
			t.Errorf("youtubeVideoID(%q) = %q, %v", link, got, err)
		}
	}
	for _, link := range []string{
		"https://bad.example/watch?v=" + id,
		"https://www.youtube.com.bad.example/watch?v=" + id,
		"https://user@www.youtube.com/watch?v=" + id,
		"https://www.youtube.com:444/watch?v=" + id,
		"ftp://youtu.be/" + id,
		"https://youtu.be/" + id + "/extra",
		"https://www.youtube.com/playlist?list=123",
		"https://www.youtube.com/watch?v=invalid",
	} {
		if _, err := youtubeVideoID(link); err == nil {
			t.Errorf("youtubeVideoID accepted %q", link)
		}
	}
}

func TestShowYouTubeMCPResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	implementation := &sdk.Implementation{Name: "test", Version: "1.0"}
	server := sdk.NewServer(implementation, nil)
	registerMobileYouTubeTool(server)
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	clientSession, err := sdk.NewClient(implementation, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()

	result, err := clientSession.CallTool(ctx, &sdk.CallToolParams{
		Name: mobileYouTubeTool, Arguments: map[string]string{"url": "https://youtu.be/7MFKy7DJsCY"},
	})
	if err != nil || result == nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("show_youtube failed: %v, %v", result, err)
	}
	content, ok := result.Content[0].(*sdk.TextContent)
	if !ok || content.Text != "[YouTube Video: 7MFKy7DJsCY]" {
		t.Fatalf("unexpected tool result: %v", result.Content)
	}
}
