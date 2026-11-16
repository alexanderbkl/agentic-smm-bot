package httpapi

import (
	"net/http"
	"strconv"

	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type usageKindDTO struct {
	Kind    string  `json:"kind"`
	Count   int64   `json:"count"`
	CostUSD float64 `json:"cost_usd"`
}

type usagePeriodDTO struct {
	TotalUSD float64        `json:"total_usd"`
	ByKind   []usageKindDTO `json:"by_kind"`
}

type usageResponse struct {
	// TotalUSD/ByKind mirror Periods.Total (kept for compatibility).
	TotalUSD float64                   `json:"total_usd"`
	ByKind   []usageKindDTO            `json:"by_kind"`
	Periods  map[string]usagePeriodDTO `json:"periods"`
}

func toUsagePeriodDTO(s domain.UsageSummary) usagePeriodDTO {
	dto := usagePeriodDTO{TotalUSD: s.TotalUSD, ByKind: make([]usageKindDTO, 0, len(s.ByKind))}
	for _, k := range s.ByKind {
		dto.ByKind = append(dto.ByKind, usageKindDTO{Kind: k.Kind, Count: k.Count, CostUSD: k.CostUSD})
	}
	return dto
}

func (s *Server) handleGetUsage(w http.ResponseWriter, r *http.Request, userID int64) {
	report, err := s.webUseCase.GetUsage(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load usage")
		return
	}
	total := toUsagePeriodDTO(report.Total)
	writeJSON(w, http.StatusOK, usageResponse{
		TotalUSD: total.TotalUSD,
		ByKind:   total.ByKind,
		Periods: map[string]usagePeriodDTO{
			"day":   toUsagePeriodDTO(report.Day),
			"week":  toUsagePeriodDTO(report.Week),
			"month": toUsagePeriodDTO(report.Month),
			"total": total,
		},
	})
}

type meResponse struct {
	ID               int64   `json:"id"`
	TelegramID       int64   `json:"telegram_id"`
	Username         string  `json:"username,omitempty"`
	FirstName        string  `json:"first_name,omitempty"`
	IsAdmin          bool    `json:"is_admin"`
	AIConsole        bool    `json:"ai_console"`
	CreditBalanceUSD float64 `json:"credit_balance_usd"`
	// Timezone is the user's IANA timezone ("UTC" when unset).
	Timezone          string `json:"timezone"`
	PreferredLanguage string `json:"preferred_language"`
}

func toMeResponse(p *application.Profile) meResponse {
	return meResponse{
		ID: p.User.ID, TelegramID: p.User.TelegramID, Username: p.User.Username,
		FirstName: p.User.FirstName, IsAdmin: p.IsAdmin, AIConsole: p.AIConsole,
		CreditBalanceUSD: p.CreditBalanceUSD,
		Timezone:         p.Timezone, PreferredLanguage: p.PreferredLanguage,
	}
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request, userID int64) {
	p, err := s.webUseCase.GetProfile(r.Context(), userID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toMeResponse(p))
}

type adminUserDTO struct {
	ID               int64   `json:"id"`
	TelegramID       int64   `json:"telegram_id"`
	Username         string  `json:"username,omitempty"`
	FirstName        string  `json:"first_name,omitempty"`
	Role             string  `json:"role"`
	CreditBalanceUSD float64 `json:"credit_balance_usd"`
	SpentUSD         float64 `json:"spent_usd"`
}

type adminUsersResponse struct {
	Users    []adminUserDTO `json:"users"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request, userID int64) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	rows, total, err := s.webUseCase.AdminListUsers(r.Context(), userID, q.Get("q"), page, pageSize)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	if page < 1 {
		page = 1
	}
	resp := adminUsersResponse{Users: make([]adminUserDTO, 0, len(rows)), Total: total, Page: page, PageSize: len(rows)}
	for _, row := range rows {
		resp.Users = append(resp.Users, adminUserDTO{
			ID: row.UserID, TelegramID: row.TelegramID, Username: row.Username, FirstName: row.FirstName,
			Role: row.Role, CreditBalanceUSD: row.CreditBalanceUSD, SpentUSD: row.SpentUSD,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

type setCreditRequest struct {
	CreditUSD float64 `json:"credit_usd"`
}

func (s *Server) handleAdminSetCredit(w http.ResponseWriter, r *http.Request, userID int64) {
	targetID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req setCreditRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.webUseCase.AdminSetCredit(r.Context(), userID, targetID, req.CreditUSD); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type setRoleRequest struct {
	Role string `json:"role"`
}

func (s *Server) handleAdminSetRole(w http.ResponseWriter, r *http.Request, userID int64) {
	targetID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req setRoleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.webUseCase.AdminSetRole(r.Context(), userID, targetID, req.Role); err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePricingMatrix(w http.ResponseWriter, r *http.Request, _ int64) {
	writeJSON(w, http.StatusOK, toPricingMatrixResponse(s.webUseCase.PricingMatrix(r.Context())))
}

func (s *Server) handleGetReferral(w http.ResponseWriter, r *http.Request, userID int64) {
	o, err := s.webUseCase.GetReferral(r.Context(), userID)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	resp := referralResponse{
		Code: o.Code, Link: o.Link, ReferredCount: o.ReferredCount, TotalEarnedUSD: o.TotalEarnedUSD,
		SharePercent: o.SharePercent, SignupBonusUSD: o.SignupBonusUSD, ReferredBonusUSD: o.ReferredBonusUSD,
		Models: make([]referralModelDTO, 0, len(o.Models)), WithdrawalsEnabled: o.WithdrawalsEnabled,
		AvailableUSD: o.AvailableUSD, ReservedUSD: o.ReservedUSD, MinRedeemUSD: o.MinRedeemUSD,
	}
	for _, m := range o.Models {
		resp.Models = append(resp.Models, referralModelDTO(m))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRedeemReferral(w http.ResponseWriter, r *http.Request, userID int64) {
	var req redeemReferralRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	redeemed, err := s.webUseCase.RedeemReferral(r.Context(), userID, req.AmountUSD)
	if err != nil {
		writeError(w, statusForOwnedResourceErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, redeemReferralResponse{RedeemedUSD: redeemed})
}
