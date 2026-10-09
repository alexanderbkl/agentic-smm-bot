package httpapi

import "net/http"

type usageKindDTO struct {
	Kind    string  `json:"kind"`
	Count   int64   `json:"count"`
	CostUSD float64 `json:"cost_usd"`
}

type usageResponse struct {
	TotalUSD float64        `json:"total_usd"`
	ByKind   []usageKindDTO `json:"by_kind"`
}

func (s *Server) handleGetUsage(w http.ResponseWriter, r *http.Request, userID int64) {
	summary, err := s.webUseCase.GetUsage(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load usage")
		return
	}
	resp := usageResponse{TotalUSD: summary.TotalUSD, ByKind: make([]usageKindDTO, 0, len(summary.ByKind))}
	for _, k := range summary.ByKind {
		resp.ByKind = append(resp.ByKind, usageKindDTO{Kind: k.Kind, Count: k.Count, CostUSD: k.CostUSD})
	}
	writeJSON(w, http.StatusOK, resp)
}
