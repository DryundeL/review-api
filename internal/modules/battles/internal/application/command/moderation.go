package command

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"review-api/internal/modules/battles/contract"
	"review-api/internal/modules/battles/internal/application/ports"
)

// ReportHandler files user reports. There is no automatic hiding: a moderator decides.
type ReportHandler struct {
	battles ports.Reader
	repo    ports.ModerationWriter
	reasons ports.ReportReasons
}

func NewReportHandler(battles ports.Reader, repo ports.ModerationWriter, reasons ports.ReportReasons) *ReportHandler {
	return &ReportHandler{battles: battles, repo: repo, reasons: reasons}
}

// Handle reports a battle the reporter can see. Own battles are forbidden, and a second open
// report is a conflict.
func (h *ReportHandler) Handle(ctx context.Context, battleID, reporterID uuid.UUID, reasonCode string) (ports.Report, error) {
	if h == nil || h.battles == nil || h.repo == nil || h.reasons == nil || reporterID == uuid.Nil {
		return ports.Report{}, contract.ErrInvalid
	}
	reasonCode = strings.TrimSpace(reasonCode)
	if reasonCode == "" {
		return ports.Report{}, contract.Field("reasonCode", contract.ReasonRequired)
	}
	if err := h.reasons.RequireActive(ctx, reasonCode); err != nil {
		return ports.Report{}, err
	}
	b, err := h.battles.Battle(ctx, battleID, reporterID)
	if err != nil {
		return ports.Report{}, err
	}
	if b.Author.ID == reporterID {
		return ports.Report{}, contract.ErrForbidden
	}
	report := ports.Report{
		ID: uuid.New(), BattleID: battleID, ReporterID: reporterID,
		ReasonCode: reasonCode, Status: ports.ReportOpen, CreatedAt: time.Now().UTC(),
	}
	if err := h.repo.InsertReport(ctx, report); err != nil {
		return ports.Report{}, fmt.Errorf("create battle report: %w", err)
	}
	return report, nil
}

// ModerationHandler holds the admin actions. Each is logged without user content.
type ModerationHandler struct {
	repo ports.ModerationWriter
}

func NewModerationHandler(repo ports.ModerationWriter) *ModerationHandler {
	return &ModerationHandler{repo: repo}
}

func (h *ModerationHandler) SetHidden(ctx context.Context, id uuid.UUID, hidden bool) error {
	if h == nil || h.repo == nil {
		return contract.ErrInvalid
	}
	if err := h.repo.SetHidden(ctx, id, hidden); err != nil {
		return fmt.Errorf("moderate battle: %w", err)
	}
	action := "battles.unhide"
	if hidden {
		action = "battles.hide"
	}
	slog.InfoContext(ctx, "admin action", "action", action, "target", "battle", "id", id)
	return nil
}

// Resolve closes a report; the reporter may report the battle again afterwards.
func (h *ModerationHandler) Resolve(ctx context.Context, reportID uuid.UUID) (ports.Report, error) {
	if h == nil || h.repo == nil {
		return ports.Report{}, contract.ErrInvalid
	}
	r, err := h.repo.ResolveReport(ctx, reportID)
	if err != nil {
		return ports.Report{}, fmt.Errorf("resolve battle report: %w", err)
	}
	slog.InfoContext(ctx, "admin action", "action", "battles.resolve_report", "target", "report", "id", reportID)
	return r, nil
}
