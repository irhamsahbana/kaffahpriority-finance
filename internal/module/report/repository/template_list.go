package repository

import (
	"codebase-app/internal/entity"
	"codebase-app/internal/infrastructure/tracing"
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/rs/zerolog/log"
)

func (r *reportRepo) GetTemplates(ctx context.Context, req *entity.GetTemplatesReq) (*entity.GetTemplatesResp, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.GetTemplates")
	defer span.End()
	type dao struct {
		TotalData int `db:"total_data"`
		entity.TemplateItem
	}
	var (
		fnName      = "repo::GetTemplates"
		data        = make([]dao, 0, req.Paginate)
		templateIds = make([]string, 0)
		resp        = new(entity.GetTemplatesResp)
		args        = make([]any, 0, 2)
	)
	resp.Items = make([]entity.TemplateItem, 0)

	query := `
		SELECT
			COUNT(*) OVER() AS total_data,
			prt.id,
			prt.user_id,
			prt.program_id,
			prt.lecturer_id,
			prt.marketer_id,
			prt.student_id,
			s.identifier as student_identifier,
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
			m.student_manager_id,
			l.academic_manager_id,
			p.name AS program_name,
			l.name AS lecturer_name,
			m.name AS marketer_name,
			s.name AS student_name,
			sm.name AS student_manager_name,
			am.name AS academic_manager_name,
			COALESCE(prt.program_fee, 0) +
			COALESCE(prt.foreign_learning_fee, 0) +
			COALESCE(prt.night_learning_fee, 0) +
			COALESCE(prt.pc_fee, 0) +
			COALESCE(prt.mt_fee, 0) +
			COALESCE(prt.cl_fee, 0) +
			COALESCE(prt.ms_fee, 0) +
			COALESCE(prt.sc_fee, 0) +
			COALESCE(prt.ln_fee, 0) +
			COALESCE(prt.overpayment_fee, 0)
			AS monthly_fee,
			EXISTS (
				SELECT 1
				FROM program_registrations pr
				WHERE pr.template_id = prt.id
				AND pr.is_paid = true
				AND pr.deleted_at IS NULL
			) AS has_registration_paid
		FROM
			program_registration_templates prt
		LEFT JOIN
			lecturers l
			ON prt.lecturer_id = l.id
		LEFT JOIN
			academic_managers am
			ON l.academic_manager_id = am.id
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
			prt.deleted_at IS NULL
	`

	if req.MarketerId != "" {
		query += ` AND prt.marketer_id = ? `
		args = append(args, req.MarketerId)
	}

	if req.StudentManagerId != "" {
		query += ` AND m.student_manager_id = ? `
		args = append(args, req.StudentManagerId)
	}

	if req.LecturerId != "" {
		query += ` AND prt.lecturer_id = ? `
		args = append(args, req.LecturerId)
	}

	if req.AcademicManagerId != "" {
		query += ` AND l.academic_manager_id = ? `
		args = append(args, req.AcademicManagerId)
	}

	if req.StudentId != "" {
		query += ` AND prt.student_id = ? `
		args = append(args, req.StudentId)
	}

	if req.ProgramId != "" {
		query += ` AND prt.program_id = ? `
		args = append(args, req.ProgramId)
	}

	if req.IsMandatoryFieldsCompleted != nil {
		if *req.IsMandatoryFieldsCompleted {
			query += ` AND prt.lecturer_id IS NOT NULL `
		} else {
			query += ` AND prt.lecturer_id IS NULL `
		}
	}

	if req.Q != "" {
		query += ` AND (
			s.name ILIKE ?
			OR s.identifier ILIKE ?
			OR p.name ILIKE ?
			OR m.name ILIKE ?
			OR sm.name ILIKE ?
			OR l.name ILIKE ?
		) `
		args = append(args,
			"%"+req.Q+"%",
			"%"+req.Q+"%",
			"%"+req.Q+"%",
			"%"+req.Q+"%",
			"%"+req.Q+"%",
			"%"+req.Q+"%",
		)
	}

	query += `
		ORDER BY
			l.academic_manager_id ASC,
			l.id ASC,
			prt.created_at ASC
		LIMIT ? OFFSET ?
	`
	args = append(args, req.Paginate, (req.Page-1)*req.Paginate)

	err := r.db.SelectContext(ctx, &data, r.db.Rebind(query), args...)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to fetch data", fnName)
		return nil, err
	}

	for _, item := range data {
		resp.Meta.TotalData = item.TotalData
		templateIds = append(templateIds, item.ID)
		item.Students = make([]entity.AddStudent, 0)
		resp.Items = append(resp.Items, item.TemplateItem)
	}

	resp.Meta.CountTotalPage(req.Page, req.Paginate, resp.Meta.TotalData)

	if len(templateIds) > 0 {
		type daos struct {
			PrtId string `db:"prt_id"`
			entity.AddStudent
		}
		var (
			daosData = make([]daos, 0)
		)
		query = `
			SELECT
				adds.prt_id,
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
			WHERE adds.prt_id IN (?)
		`

		query, args, err := sqlx.In(query, templateIds)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to build query", fnName)
			return nil, err
		}

		query = r.db.Rebind(query)
		err = r.db.SelectContext(ctx, &daosData, query, args...)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("%s - failed to fetch additional students", fnName)
			return nil, err
		}

		for i, item := range resp.Items {
			for _, data := range daosData {
				if item.ID == data.PrtId {
					resp.Items[i].Students = append(resp.Items[i].Students, data.AddStudent)
				}
			}
		}
	}

	return resp, nil
}
