package repository

import (
	"codebase-app/internal/entity"
	"codebase-app/internal/infrastructure/tracing"
	"codebase-app/pkg/errmsg"
	"context"
	"database/sql"

	"github.com/rs/zerolog/log"
)

func (r *reportRepo) GetTemplate(ctx context.Context, req *entity.GetTemplateReq) (*entity.GetTemplateResp, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.GetTemplate")
	defer span.End()
	var (
		fnName = "repo::GetTemplate"
		resp   = new(entity.GetTemplateResp)
	)
	resp.Students = make([]entity.AddStudent, 0)

	query := `
		SELECT
			prt.id,
			prt.user_id,
			prt.program_id,
			prt.lecturer_id,
			prt.marketer_id,
			prt.student_id,
			s.identifier AS student_identifier,
			prt.days,
			prt.program_fee,
			prt.administration_fee,
			prt.administration_in_commission,
			prt.foreign_learning_fee,
			prt.night_learning_fee,
			prt.is_itp,
			prt.is_ssp,
			prt.pc_fee,
			prt.mt_fee,
			prt.cl_fee,
			prt.ms_fee,
			prt.sc_fee,
			prt.ln_fee,
			prt.marketer_commission_fee,
			prt.overpayment_fee,
			prt.hr_fee,
			prt.marketer_gifts_fee,
			prt.closing_fee_for_office,
			prt.closing_fee_for_reward,
			prt.notes,
			prt.created_at,
			prt.updated_at,
			prt.deleted_at,
			p.acquisition_rights AS program_acquisition_rights,

			m.student_manager_id,
			l.name AS lecturer_name,
			m.name AS marketer_name,
			sm.name AS student_manager_name,
			s.name AS student_name,
			p.name AS program_name
		FROM
			program_registration_templates prt
		LEFT JOIN
			lecturers l
			ON prt.lecturer_id = l.id
		LEFT JOIN
			marketers m
			ON prt.marketer_id = m.id
		LEFT JOIN
			student_managers sm
			ON m.student_manager_id = sm.id
		JOIN
			students s
			ON prt.student_id = s.id
		JOIN
			programs p
			ON prt.program_id = p.id
		WHERE
			prt.id = ?
	`
	if !req.WithDeleted {
		query += " AND prt.deleted_at IS NULL"
	}

	err := r.db.GetContext(ctx, resp, r.db.Rebind(query), req.ID)
	if err != nil {
		if err == sql.ErrNoRows {
			log.Ctx(ctx).Warn().Err(err).Any("req", req).Msgf("%s - data not found", fnName)
			return nil, errmsg.NewCustomErrors(404).SetMessage("Template tidak ditemukan")
		}
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to fetch data", fnName)
		return nil, err
	}

	query = `
		SELECT
			adds.student_id,
			CASE
				WHEN s.id IS NULL THEN adds.name
				ELSE s.name
			END AS name
		FROM
			prt_additional_students adds
		LEFT JOIN
			students s
			ON adds.student_id = s.id
		WHERE
			adds.prt_id = ?
	`

	err = r.db.SelectContext(ctx, &resp.Students, r.db.Rebind(query), req.ID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to fetch additional students", fnName)
		return nil, err
	}

	return resp, nil
}

func (r *reportRepo) RestoreTemplate(ctx context.Context, req *entity.GetTemplateReq) error {
	ctx, span := tracing.StartSpan(ctx, "repo.RestoreTemplate")
	defer span.End()

	_, err := r.db.ExecContext(ctx, r.db.Rebind(`
		UPDATE program_registration_templates SET deleted_at = NULL WHERE id = ?
	`), req.ID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to restore template")
		return err
	}

	return nil
}
