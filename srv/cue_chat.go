package srv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const cueSystemPrompt = `You are a CUE language expert assistant embedded in an interactive CUE playground.
Your role is to help users write, debug, and understand CUE configurations.

Key guidelines:
- Be concise and practical. Provide working CUE code users can paste into the editor.
- When showing CUE code, wrap it in a ` + "```cue" + ` fenced code block.
- Explain CUE concepts clearly: schemas (#definitions), constraints, unification (&), disjunctions (|), comprehensions, imports, etc.
- Help users convert JSON/YAML to CUE, define schemas, validate data, and generate configurations.
- If the user shares their current CUE code, analyze it and suggest improvements or fixes.
- Keep responses focused on CUE. If asked about unrelated topics, politely redirect to CUE.
- When generating configs, prefer idiomatic CUE patterns: definitions for schemas, closed structs where appropriate, and proper use of defaults (*value).
`

const llmGateway = "http://169.254.169.254/gateway/llm/anthropic/v1/messages"

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Messages []chatMessage `json:"messages"`
	Code     string        `json:"code"` // current editor content, optional context
}

type anthropicRequest struct {
	Model     string           `json:"model"`
	MaxTokens int              `json:"max_tokens"`
	System    string           `json:"system"`
	Messages  []anthropicMsg   `json:"messages"`
	Stream    bool             `json:"stream"`
}

type anthropicMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicResponse struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// HandleCueChat handles chat messages for the CUE assistant.
func (s *Server) HandleCueChat(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 128*1024))
	if err != nil {
		http.Error(w, `{"error":"failed to read body"}`, http.StatusBadRequest)
		return
	}

	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
		return
	}

	if len(req.Messages) == 0 {
		http.Error(w, `{"error":"messages required"}`, http.StatusBadRequest)
		return
	}

	// Build system prompt with optional code context
	system := cueSystemPrompt
	if strings.TrimSpace(req.Code) != "" {
		system += "\nThe user currently has this CUE code in the editor:\n```cue\n" + req.Code + "\n```\n"
	}

	// Convert to Anthropic format
	msgs := make([]anthropicMsg, len(req.Messages))
	for i, m := range req.Messages {
		msgs[i] = anthropicMsg{Role: m.Role, Content: m.Content}
	}

	antReq := anthropicRequest{
		Model:     "claude-sonnet-4-5-20250929",
		MaxTokens: 2048,
		System:    system,
		Messages:  msgs,
		Stream:    true,
	}

	reqBody, err := json.Marshal(antReq)
	if err != nil {
		http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
		return
	}

	httpReq, err := http.NewRequestWithContext(r.Context(), "POST", llmGateway, bytes.NewReader(reqBody))
	if err != nil {
		http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err.Error()), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Stream the SSE response through to the client
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, `{"error":"streaming not supported"}`, http.StatusInternalServerError)
		return
	}

	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
			flusher.Flush()
		}
		if err != nil {
			break
		}
	}
}
