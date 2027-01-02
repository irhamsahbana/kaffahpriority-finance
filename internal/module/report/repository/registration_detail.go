package repository

import (
	"codebase-app/internal/entity"
	"codebase-app/internal/infrastructure/tracing"
	"codebase-app/pkg/errmsg"
	"context"
	"database/sql"

	"github.com/rs/zerolog/log"
)

func (r *reportRepo) GetRegistration(ctx context.Context, req *entity.GetRegistrationReq) (*entity.GetRegistrationResp, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.GetRegistration")
	defer span.End()
	var (
		fnName = "repo::GetRegistration"
		resp   = new(entity.GetRegistrationResp)
	)
	resp.Students = make([]entity.AddStudent, 0)

	query := `
		SELECT
			pr.batch,
			pr.is_paid,
			pr.id,
			pr.template_id,
			pr.program_id,
			pr.marketer_id,
			pr.lecturer_id,
			pr.student_id,
			m.student_manager_id,
			s.identifier AS student_identifier,
			sm.name AS student_manager_name,
			pr.days,
			pr.program_name,
			pr.program_fee,
			pr.administration_fee,
			pr.administration_in_commission,
			pr.foreign_learning_fee,
			pr.is_itp,
			pr.is_ssp,
			pr.pc_fee,
			pr.mt_fee,
			pr.cl_fee,
			pr.ms_fee,
			pr.sc_fee,
			pr.ln_fee,
			pr.program_meetings,
			pr.initial_fee,
			pr.is_full_fee,
			pr.program_fee_per_meeting,
			pr.full_fee,
			pr.mentor_detail_fee_used,
			pr.night_learning_fee,
			pr.marketer_commission_fee,
			pr.overpayment_fee,
			pr.hr_fee,
			pr.mentor_detail_fee AS hr_fee_for_mentor,
			pr.hr_detail_fee AS hr_fee_for_hr,
			pr.marketer_gifts_fee,
			pr.closing_fee_for_office,
			pr.closing_fee_for_reward,
			pr.created_at,
			pr.updated_at,
			pr.paid_at,
			CASE
				WHEN
					pr.allocated_at IS NULL AND 
					pr.parent_id IS NOT NULL 
					THEN parent.allocated_at
				ELSE pr.allocated_at
			END AS allocated_at,
			pr.notes,
			pr.notes_for_category,
			pr.category,
			(
				COALESCE(pr.administration_fee, 0)
				+ COALESCE(pr.program_fee, 0)
				+ COALESCE(pr.overpayment_fee, 0)
				+ COALESCE(pr.night_learning_fee, 0)
				+ COALESCE(pr.foreign_learning_fee, 0)
				+ COALESCE(pr.pc_fee, 0)
				+ COALESCE(pr.mt_fee, 0)
				+ COALESCE(pr.cl_fee, 0)
				+ COALESCE(pr.ms_fee, 0)
				+ COALESCE(pr.sc_fee, 0)
				+ COALESCE(pr.ln_fee, 0)
				- COALESCE(pr.marketer_commission_fee, 0)
				- COALESCE(pr.marketer_gifts_fee, 0)
				- COALESCE(pr.hr_fee, 0)
				- COALESCE(pr.overpayment_fee, 0)
				- COALESCE(pr.closing_fee_for_office, 0)
				- COALESCE(pr.closing_fee_for_reward, 0)
			) AS profit,
			l.name AS lecturer_name,
			m.name AS marketer_name,
			s.name AS student_name,
			p.name AS program_name,
			CASE
				WHEN COALESCE(pr.hr_detail_fee, 0) <= 0 THEN 0
				ELSE FLOOR(COALESCE(pr.hr_detail_fee, 0) / 40000)
			END AS program_acquisition_rights
		FROM
			program_registrations pr
		LEFT JOIN
			lecturers l
			ON pr.lecturer_id = l.id
		JOIN
			marketers m
			ON pr.marketer_id = m.id
		JOIN
			student_managers sm
			ON m.student_manager_id = sm.id
		JOIN
			students s
			ON pr.student_id = s.id
		JOIN
			programs p
			ON pr.program_id = p.id
		LEFT JOIN
			program_registrations parent
			ON pr.parent_id = parent.id
		WHERE
			pr.id = ?
			AND pr.deleted_at IS NULL
	`

	err := r.db.GetContext(ctx, resp, r.db.Rebind(query), req.ID)
	if err != nil {
		if err == sql.ErrNoRows {
			log.Ctx(ctx).Warn().Err(err).Any("req", req).Msgf("%s - registration not found", fnName)
			return nil, errmsg.NewCustomErrors(404).SetMessage("Registrasi tidak ditemukan")
		}
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to fetch data", fnName)
		return nil, err
	}

	query = `
		SELECT
			prs.student_id,
			CASE
				WHEN s.id IS NULL THEN prs.name
				ELSE s.name
			END AS name
		FROM
			pr_additional_students prs
		LEFT JOIN
			students s
			ON prs.student_id = s.id
		WHERE
			prs.pr_id = ?
	`

	err = r.db.SelectContext(ctx, &resp.Students, r.db.Rebind(query), req.ID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to fetch additional students", fnName)
		return nil, err
	}

	return resp, nil
}
