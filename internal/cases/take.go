package cases

import (
	"context"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
)

// requireAssignee memastikan pemanggil adalah PJ kasus dan kasus belum selesai.
// Dipakai endpoint tulis yang hanya boleh dilakukan oleh PJ (verifikasi,
// pengelolaan pihak, penelaahan, pemeriksaan, dan keputusan).
//
// Sejak revisi #8 (R2) tidak ada lagi self-assign: penugasan dilakukan admin
// lewat Assign, sehingga fungsi ini murni pemeriksaan akses.
func (s *Service) requireAssignee(ctx context.Context, q db.DBTX, reportID, userID int64) (accessInfo, error) {
	info, err := s.loadAccessWith(ctx, q, reportID)
	if err != nil {
		return accessInfo{}, err
	}
	if info.status == string(workflow.Selesai) {
		return accessInfo{}, httpx.ErrConflict("Kasus sudah selesai dan tidak dapat diubah.")
	}
	if info.assignedTo == nil || *info.assignedTo != userID {
		return accessInfo{}, httpx.ErrForbidden()
	}
	return info, nil
}
