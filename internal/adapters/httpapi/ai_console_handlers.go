package httpapi

import (
	"net/http"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

// --- AI console ------------------------------------------------------------

type aiMessageDTO struct {
	ID        int64  `json:"id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	ToolName  string `json:"tool_name,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

type aiPendingDTO struct {
	ID     int64  `json:"id"`
	Tool   string `json:"tool"`
	Prompt string `json:"prompt"`
}

type aiStateResponse struct {
	Model    string         `json:"model"`
	Messages []aiMessageDTO `json:"messages"`
	Pending  *aiPendingDTO  `json:"pending,omitempty"`
}

type aiAskRequest struct {
	Text string `json:"text"`
}

type aiDecisionRequest struct {
	Approve bool `json:"approve"`
}

type aiReplyResponse struct {
	Text    string        `json:"text"`
	Pending *aiPendingDTO `json:"pending,omitempty"`
}

func (s *Server) handleAIConsoleState(w http.ResponseWriter, r *http.Request, userID int64) {
	if s.webUseCase == nil {
		writeError(w, http.StatusNotImplemented, "ai console is not configured")
		return
	}
	state, err := s.webUseCase.AIConsoleState(r.Context(), userID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	resp := aiStateResponse{Model: state.Model, Messages: make([]aiMessageDTO, 0, len(state.Messages))}
	for _, m := range state.Messages {
		// Tool results are internal plumbing; showing them would bury the
		// conversation. Only user and assistant turns are surfaced.
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		if m.Content == "" {
			continue
		}
		resp.Messages = append(resp.Messages, aiMessageDTO{
			ID: m.ID, Role: m.Role, Content: m.Content,
			ToolName: m.ToolName, CreatedAt: m.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	if state.Pending != nil {
		resp.Pending = &aiPendingDTO{
			ID:     state.Pending.ID,
			Tool:   state.Pending.Tool,
			Prompt: state.Pending.Summary,
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAIConsoleAsk(w http.ResponseWriter, r *http.Request, userID int64) {
	var req aiAskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusBadRequest, "text is required")
		return
	}
	reply, err := s.webUseCase.AIConsoleAsk(r.Context(), userID, req.Text)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.toAIReply(reply))
}

func (s *Server) handleAIConsoleDecide(w http.ResponseWriter, r *http.Request, userID int64) {
	actionID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid action id")
		return
	}
	var req aiDecisionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	reply, err := s.webUseCase.AIConsoleDecide(r.Context(), userID, actionID, req.Approve)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.toAIReply(reply))
}

func (s *Server) handleAIConsoleReset(w http.ResponseWriter, r *http.Request, userID int64) {
	if err := s.webUseCase.AIConsoleReset(r.Context(), userID); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) toAIReply(reply *application.AIReply) aiReplyResponse {
	out := aiReplyResponse{}
	if reply == nil {
		return out
	}
	out.Text = reply.Text
	if reply.PendingActionID != 0 {
		out.Pending = &aiPendingDTO{
			ID:     reply.PendingActionID,
			Tool:   reply.PendingTool,
			Prompt: reply.PendingSummary,
		}
	}
	return out
}
