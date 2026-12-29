package read

import (
	"github.com/jackc/pgx/v5"

	"review-api/internal/modules/gamification/internal/application/ports"
)

// VisibleProfileSQL takes the user id and returns the wallet with the equipped items others see.
const VisibleProfileSQL = `
	SELECT p.user_id, p.points_balance,
		COALESCE(ac.background, ''), COALESCE(ac.avatar_frame, ''), COALESCE(ac.backdrop, ''),
		COALESCE(ac.nameplate, ''), COALESCE(ac.badge, '')
	FROM gamification_profiles p
	INNER JOIN author_cosmetics ac ON ac.user_id = p.user_id
	WHERE p.user_id = $1
`

// ScanVisibleProfile reads a VisibleProfileSQL row.
func ScanVisibleProfile(row pgx.Row) (ports.Profile, error) {
	var p ports.Profile
	err := row.Scan(
		&p.UserID, &p.PointsBalance, &p.EquippedBackground, &p.EquippedAvatarFrame, &p.EquippedBackdrop,
		&p.EquippedNameplate, &p.EquippedBadge,
	)
	return p, err
}
