package srv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

type cueRequest struct {
	Code   string `json:"code"`
	Format string `json:"format"` // "json", "yaml", "text", or "" (default: json)
}

type cueResponse struct {
	Output string `json:"output"`
	Error  string `json:"error,omitempty"`
}

// HandleCuePlayground serves the CUE playground page.
func (s *Server) HandleCuePlayground(w http.ResponseWriter, r *http.Request) {
	base := publicBaseURL(r)
	userEmail := strings.TrimSpace(r.Header.Get("X-ExeDev-Email"))

	data := struct {
		PageURL   string
		UserEmail string
		LogoutURL string
	}{
		PageURL:   base + "/tools/cue",
		UserEmail: userEmail,
		LogoutURL: "/__exe.dev/logout",
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.renderTemplate(w, "cue.html", data); err != nil {
		http.Error(w, "Failed to render page", http.StatusInternalServerError)
	}
}

// HandleCueEval evaluates CUE code and returns the result.
func (s *Server) HandleCueEval(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024)) // 64KB max
	if err != nil {
		jsonError(w, "failed to read request body", http.StatusBadRequest)
		return
	}

	var req cueRequest
	if err := json.Unmarshal(body, &req); err != nil {
		jsonError(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Code) == "" {
		jsonError(w, "code is required", http.StatusBadRequest)
		return
	}

	format := req.Format
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "yaml" && format != "text" && format != "ast" {
		jsonError(w, "format must be json, yaml, text, or ast", http.StatusBadRequest)
		return
	}

	resp := cueResponse{}

	if format == "ast" {
		// Parse AST in-process using CUE Go library
		result, err := parseCueAST(req.Code)
		if err != nil {
			resp.Error = err.Error()
		} else {
			resp.Output = result
		}
	} else {
		// Write code to a temp file
		tmpFile, err := os.CreateTemp("", "cue-playground-*.cue")
		if err != nil {
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		defer os.Remove(tmpFile.Name())

		if _, err := tmpFile.WriteString(req.Code); err != nil {
			tmpFile.Close()
			jsonError(w, "internal error", http.StatusInternalServerError)
			return
		}
		tmpFile.Close()

		// Run cue export with a timeout
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		args := []string{"export", "--out", format, tmpFile.Name()}
		cmd := exec.CommandContext(ctx, "cue", args...)

		output, err := cmd.CombinedOutput()
		if err != nil {
			resp.Error = strings.TrimSpace(string(output))
			if resp.Error == "" {
				resp.Error = err.Error()
			}
		} else {
			resp.Output = string(output)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(cueResponse{Error: msg})
}
