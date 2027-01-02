package repository

import (
	"codebase-app/internal/entity"
	"codebase-app/internal/infrastructure/tracing"
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
	"github.com/oklog/ulid/v2"
	"github.com/rs/zerolog/log"
)

func (r *reportRepo) GenerateRegistrationReports(ctx context.Context, req *entity.GenerateRegistrationsReq) error {
	ctx, span := tracing.StartSpan(ctx, "repo.GenerateRegistrationReports")
	defer span.End()

	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to begin transaction")
		return err
	}
	defer tx.Rollback()

	// get all templates from the database that are not deleted
	templateIds := []string{}

	queryTemplates := `
		SELECT
			id
		FROM
			program_registration_templates
		WHERE
			deleted_at IS NULL
			AND marketer_id IS NOT NULL
		ORDER BY
			created_at ASC
	`

	// query all templates that are not deleted and have a marketer_id set
	if err := tx.SelectContext(ctx, &templateIds, queryTemplates); err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to select templates")
		return err
	}

	// query all deleted templates
	deletedTemplateIds := []string{}
	queryDeletedTemplates := `
		SELECT
			id
		FROM
			program_registration_templates
		WHERE
			deleted_at IS NOT NULL
	`

	if err := tx.SelectContext(ctx, &deletedTemplateIds, queryDeletedTemplates); err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to select deleted templates")
		return err
	}

	// delete registration that their master (template) has been deleted
	if len(deletedTemplateIds) > 0 {
		queryDeleteRegistrations := `
			UPDATE
				program_registrations
			SET
				deleted_at = NOW()
			WHERE
				template_id = ANY($1)
				AND deleted_at IS NULL
				AND is_paid = FALSE
				AND TO_CHAR(created_at AT TIME ZONE $2, 'YYYY-MM') = TO_CHAR(NOW() AT TIME ZONE $2, 'YYYY-MM')
		`

		if _, err := tx.ExecContext(ctx, queryDeleteRegistrations,
			pq.Array(deletedTemplateIds),
			req.Timezone,
		); err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("failed to delete registrations")
			return err
		}
	}

	// setup create registration batch
	batchId := ulid.Make().String()
	queryInsertRegistration := r.db.Rebind(queryInsertRegistration)
	queryStudents := r.db.Rebind(queryStudents)
	queryInsertStudents := r.db.Rebind(queryInsertStudents)

	for i, templateId := range templateIds {
		ctx, spanTemplate := tracing.StartSpan(ctx, fmt.Sprintf("repo.GenerateRegistrationReports:templateId:%s", templateId))
		defer spanTemplate.End()

		// check if registration already exists for this template in the current month
		var programName, studentName string
		var lecturerName *string
		err = tx.QueryRowxContext(ctx, r.db.Rebind(queryCheckRegistrationExists),
			templateId, req.Timezone, req.Timezone, req.Timezone, req.Timezone,
		).Scan(&programName, &lecturerName, &studentName)

		// if registration already exists, skip this template
		if err == nil {
			continue
		} else if err != sql.ErrNoRows {
			log.Ctx(ctx).Error().Err(err).Str("templateId", templateId).Any("req", req).Msgf("failed to check if registration exists")
			return err
		}

		// if registration does not exist, proceed to insert
		fmt.Printf("[INFO] %d/%d - Template %s: GENERATING...\n", i+1, len(templateIds), templateId)

		// insert into program_registrations
		programRegistrationId := ulid.Make().String()
		var students = make([]entity.AddStudent, 0)

		args := []any{
			templateId,
			programRegistrationId,
			req.UserID,
			batchId,
		}

		// insert into program_registrations
		if _, err := tx.ExecContext(ctx, queryInsertRegistration, args...); err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to insert program registration")
			return err
		}

		// fetch additional students from prt_additional_students
		err = tx.SelectContext(ctx, &students, queryStudents, templateId)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to select additional students")
			return err
		}

		// insert into pr_additional_students
		for _, student := range students {
			_, err = tx.ExecContext(ctx, queryInsertStudents,
				ulid.Make().String(), programRegistrationId, student.StudentID, student.Name,
			)
			if err != nil {
				log.Ctx(ctx).Error().Err(err).Any("req", req).Any("template_id", templateId).Msgf("failed to insert additional students")
				return err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to commit transaction")
		return err
	}

	fmt.Printf("[SUCCESS] Finished generating reports.\n")
	return nil
}

var queryInsertRegistration = `
WITH template AS (
	SELECT
		prt.id,
		prt.program_id,
		prt.lecturer_id,
		prt.marketer_id,
		prt.student_id,
		prt.is_itp,
		prt.is_ssp,
		p.name AS program_name,
		p.acquisition_rights,
		p.full_fee,
		prt.program_fee,
		p.price_per_meeting AS program_fee_per_meeting,
		prt.administration_fee,
		prt.administration_in_commission,
		prt.foreign_learning_fee,
		prt.night_learning_fee,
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
		prt.days,
		prt.notes
	FROM
		program_registration_templates prt
	JOIN
		programs p
		ON prt.program_id = p.id
	WHERE
		prt.id = ?
		AND prt.deleted_at IS NULL
)
INSERT INTO program_registrations (
	id,
	template_id,
	user_id,
	program_id,
	lecturer_id,
	marketer_id,
	student_id,
	batch,
	program_name,
	program_fee,
	program_fee_per_meeting,
	full_fee,
	program_meetings,
	program_acquisition_rights,
	administration_fee,
	administration_in_commission,
	foreign_learning_fee,
	night_learning_fee,
	is_itp,
	is_ssp,
	pc_fee,
	mt_fee,
	cl_fee,
	ms_fee,
	sc_fee,
	ln_fee,
	marketer_commission_fee,
	overpayment_fee,
	hr_fee,
	mentor_detail_fee,
	mentor_detail_fee_used,
	hr_detail_fee,
	marketer_gifts_fee,
	closing_fee_for_office,
	closing_fee_for_reward,
	days,
	notes,
	notes_for_lecturer_wage,
	allocated_at
)
SELECT
	?,
	(SELECT id FROM template),
	?,
	(SELECT program_id FROM template),
	(SELECT lecturer_id FROM template),
	(SELECT marketer_id FROM template),
	(SELECT student_id FROM template),
	?,
	(SELECT program_name FROM template),
	(SELECT program_fee FROM template),
	(SELECT program_fee_per_meeting FROM template),
	(SELECT full_fee FROM template),
	0,
	(CASE WHEN (SELECT is_itp FROM template) OR (SELECT is_ssp FROM template) THEN 2 ELSE 1 END * (SELECT acquisition_rights FROM template)),
	(SELECT administration_fee FROM template),
	(SELECT administration_in_commission FROM template),
	(SELECT foreign_learning_fee FROM template),
	(SELECT night_learning_fee FROM template),
	(SELECT is_itp FROM template),
	(SELECT is_ssp FROM template),
	(SELECT pc_fee FROM template),
	(SELECT mt_fee FROM template),
	(SELECT cl_fee FROM template),
	(SELECT ms_fee FROM template),
	(SELECT sc_fee FROM template),
	(SELECT ln_fee FROM template),
	(SELECT marketer_commission_fee FROM template),
	(SELECT overpayment_fee FROM template),
	(SELECT hr_fee FROM template),
	(SELECT hr_fee - (40000 * CASE WHEN (SELECT is_itp FROM template) OR (SELECT is_ssp FROM template) THEN 2 ELSE 1 END * (SELECT acquisition_rights FROM template)) FROM template),
	NULL,
	(40000 * CASE WHEN (SELECT is_itp FROM template) OR (SELECT is_ssp FROM template) THEN 2 ELSE 1 END * (SELECT acquisition_rights FROM template)),
	(SELECT marketer_gifts_fee FROM template),
	(SELECT closing_fee_for_office FROM template),
	(SELECT closing_fee_for_reward FROM template),
	(SELECT days FROM template),
	(SELECT notes FROM template),
	-- get the latest notes_for_lecturer_wage for the same program, lecturer, and student
	(
		SELECT
			COALESCE(prr.notes_for_lecturer_wage, '')
		FROM
			program_registrations prr
		WHERE
			prr.program_id = (SELECT program_id FROM template)
			AND
			prr.lecturer_id = (SELECT lecturer_id FROM template)
			AND
			prr.student_id = (SELECT student_id FROM template)
			AND
			prr.deleted_at IS NULL
		ORDER BY
			prr.id DESC
			LIMIT 1
	),
	NOW()
`

var queryStudents = `
	SELECT
		adds.student_id,
		adds.name
	FROM
		prt_additional_students adds
	WHERE
		adds.prt_id = ?
`

var queryInsertStudents = `
	INSERT INTO pr_additional_students (
		id,
		pr_id,
		student_id,
		name
	) VALUES (?, ?, ?, ?)
`

var queryCheckRegistrationExists = `
	SELECT
		p.name AS program_name,
		l.name AS lecturer_name,
		s.name AS student_name
	FROM
		program_registrations pr
	JOIN
		programs p
		ON pr.program_id = p.id
	LEFT JOIN
		lecturers l
		ON pr.lecturer_id = l.id
	JOIN
		students s
		ON pr.student_id = s.id
	WHERE
		pr.deleted_at IS NULL
		AND pr.template_id = ?
        AND pr.allocated_at AT TIME ZONE ? >= date_trunc('month', NOW() AT TIME ZONE ?)
        AND pr.allocated_at AT TIME ZONE ? < date_trunc('month', NOW() AT TIME ZONE ?) + interval '1 month'
	LIMIT 1
`
