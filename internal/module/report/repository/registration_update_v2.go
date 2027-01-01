package repository

import (
	"codebase-app/internal/entity"
	"codebase-app/internal/infrastructure/tracing"
	"codebase-app/pkg/errmsg"
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/oklog/ulid/v2"
	"github.com/rs/zerolog/log"
)

func (r *reportRepo) UpdateRegistrationV2(ctx context.Context, req *entity.UpdateRegistrationReq) (*entity.UpdateRegistrationResp, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.UpdateRegistrationV2")
	defer span.End()

	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to begin transaction")
		return nil, err
	}
	defer tx.Rollback()

	currentReg, err := r.GetRegistration(ctx, &entity.GetRegistrationReq{ID: req.ID})
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to get registration")
		return nil, err
	}

	// An omitted or null flag uses the edited registration's allocation when its fees are propagated.
	if req.AdministrationInCommission == nil {
		query := `
			SELECT administration_in_commission FROM program_registrations
			WHERE id = ? AND deleted_at IS NULL
			FOR NO KEY UPDATE
		`
		resolved := *req
		if err := tx.GetContext(ctx, &resolved.AdministrationInCommission, tx.Rebind(query), req.ID); err != nil {
			log.Ctx(ctx).Error().Err(err).Str("registration_id", req.ID).Msg("failed to read administration allocation")
			return nil, err
		}
		req = &resolved
	}

	// check duplicate allocation
	if len(req.AllocatedAt) >= 7 {
		targetMonth := req.AllocatedAt[:7]
		collisionID, paidAt, isPaid, err := r.checkAllocationCollision(ctx, tx, currentReg.TemplateID, targetMonth, req.ID)
		if err != nil {
			return nil, err
		}
		if collisionID != nil && isPaid {
			// Format allocation from YYYY-MM to MMMM YYYY
			allocationFormatted := targetMonth
			if len(targetMonth) == 7 { // YYYY-MM format
				// convert month to full month name
				monthNames := map[string]string{
					"01": "Januari", "02": "Februari", "03": "Maret",
					"04": "April", "05": "Mei", "06": "Juni",
					"07": "Juli", "08": "Agustus", "09": "September",
					"10": "Oktober", "11": "November", "12": "Desember",
				}
				month := targetMonth[5:7]
				year := targetMonth[0:4]
				if monthName, ok := monthNames[month]; ok {
					allocationFormatted = monthName + " " + year
				}
			}

			paidAtStr := "tanpa tanggal pembayaran"
			if paidAt.Valid {
				paidAtStr = paidAt.Time.Format("02 January 2006 15:04")
			}

			return nil, errmsg.NewCustomErrors(409).SetMessage("Alokasi untuk bulan " + allocationFormatted + " sudah ada untuk template ini (dibayar pada: " + paidAtStr + ")")
		}
	}

	shouldResetFees, err := r.shouldResetFees(ctx, currentReg, req)
	if err != nil {
		return nil, err
	}

	err = r.updateRegistrationMetadata(ctx, tx, req, shouldResetFees)
	if err != nil {
		return nil, err
	}

	err = r.updateRegistrationAdditionalStudents(ctx, tx, req)
	if err != nil {
		return nil, err
	}

	if req.IsUpdateTemplate {
		err = r.processTemplatePropagation(ctx, tx, currentReg, req)
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("failed to commit transaction")
		return nil, err
	}

	resp := new(entity.UpdateRegistrationResp)
	resp.ID = req.ID
	resp.AdministrationInCommission = req.AdministrationInCommission

	return resp, nil
}

type programDetails struct {
	Name              string  `db:"name"`
	PricePerMeeting   float64 `db:"price_per_meeting"`
	FullFee           float64 `db:"full_fee"`
	AcquisitionRights int64   `db:"acquisition_rights"`
	CommissionFee     float64 `db:"commission_fee"`
}

func (program *programDetails) replacementCommission(req *entity.UpdateRegistrationReq) float64 {
	// A replacement uses the program default and adds the administration actually stored with it.
	if req.AdministrationInCommission != nil && *req.AdministrationInCommission && req.AdministrationFee != nil {
		return program.CommissionFee + *req.AdministrationFee
	}
	return program.CommissionFee
}

func (r *reportRepo) fetchProgramDetails(ctx context.Context, tx *sqlx.Tx, programID string) (*programDetails, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.fetchProgramDetails")
	defer span.End()

	queryProgram := `
		SELECT
			name,
			price_per_meeting,
			full_fee,
			acquisition_rights,
			commission_fee
		FROM
			programs
		WHERE
			id = ?
			AND deleted_at IS NULL
	`

	var program programDetails
	err := tx.GetContext(ctx, &program, tx.Rebind(queryProgram), programID)
	if err != nil {
		if err == sql.ErrNoRows {
			log.Ctx(ctx).Warn().Err(err).Any("programID", programID).Msgf("program tidak ditemukan")
			return nil, errmsg.NewCustomErrors(404).SetMessage("program tidak ditemukan")
		}
		log.Ctx(ctx).Error().Err(err).Any("programID", programID).Msgf("failed to fetch program details")
		return nil, err
	}
	return &program, nil
}

func (r *reportRepo) shouldResetFees(ctx context.Context, currentReg *entity.GetRegistrationResp, req *entity.UpdateRegistrationReq) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.shouldResetFees")
	defer span.End()

	// Check if reset is needed
	lecturerChanged := false
	// lecturer_id is changed from NULL to non-NULL
	if (currentReg.LecturerID == nil && req.LecturerId != nil) ||
		// lecturer_id is changed from non-NULL to NULL
		(currentReg.LecturerID != nil && req.LecturerId == nil) ||
		// lecturer_id is changed from non-NULL to non-NULL with different value
		(currentReg.LecturerID != nil && req.LecturerId != nil && *currentReg.LecturerID != *req.LecturerId) {
		lecturerChanged = true
	}

	// specify timezone
	loc, err := time.LoadLocation("Asia/Makassar")
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to load location")
		return false, err
	}

	var currentRegistrationAllocatedAtTime time.Time
	if currentReg.AllocatedAt != nil && *currentReg.AllocatedAt != "" {
		// convert from string to time
		currentRegistrationAllocatedAtTime, err = time.ParseInLocation(time.RFC3339Nano, *currentReg.AllocatedAt, loc)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to parse allocated_at")
			return false, err
		}
	}

	// Compare months (YYYY-MM)
	currentMonth := currentRegistrationAllocatedAtTime.In(loc).Format("2006-01")
	newMonth := req.AllocatedAt[0:7]
	monthChanged := currentMonth != newMonth

	return lecturerChanged || monthChanged, nil
}

func (r *reportRepo) updateRegistrationMetadata(ctx context.Context, tx *sqlx.Tx, req *entity.UpdateRegistrationReq, shouldResetFees bool) error {
	ctx, span := tracing.StartSpan(ctx, "repo.updateRegistrationMetadata")
	defer span.End()

	program, err := r.fetchProgramDetails(ctx, tx, req.ProgramId)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to get program data")
		return err
	}

	var currentReg *entity.GetRegistrationResp
	currentReg, err = r.GetRegistration(ctx, &entity.GetRegistrationReq{ID: req.ID})
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to get registration")
		return err
	}

	// Reset upgrade-derived fees when either upgrade flag changes.
	upgradeChanged := req.IsITP != currentReg.IsITP || req.IsSSP != currentReg.IsSSP

	var multiplier int64 = 1
	if req.IsITP || req.IsSSP {
		multiplier = entity.UpgradeMultiplier
	}
	// if category is "additional, skip this and set mentorDetailFee to take all value form req.hrFee"
	var mentorDetailFee float64
	if currentReg.HRFeeForMentor != nil {
		mentorDetailFee = *currentReg.HRFeeForMentor
	}

	var hrDetailFee float64
	if currentReg.HRFeeForHR != nil {
		hrDetailFee = *currentReg.HRFeeForHR
	}

	var programAcquisitionRights int64 = int64(currentReg.ProgramAcquisitionRights)
	if upgradeChanged {
		programAcquisitionRights = multiplier * program.AcquisitionRights
		hrDetailFee = 40000 * float64(programAcquisitionRights)
		if req.Category == "additional" {
			mentorDetailFee = req.HRFee
			hrDetailFee = 0
		} else {
			mentorDetailFee = req.HRFee - hrDetailFee
		}
	} else {
		mentorDetailFee = req.HRFee - hrDetailFee
	}

	query := `
		UPDATE program_registrations SET
			lecturer_id = ?,
			marketer_id = ?,
			program_name = ?,
			program_fee_per_meeting = ?,
			full_fee = ?,
			program_acquisition_rights = ?,
			program_fee = ?,
			administration_fee = ?,
			administration_in_commission = ?,
			foreign_learning_fee = ?,
			night_learning_fee = ?,
			pc_fee = ?,
			mt_fee = ?,
			cl_fee = ?,
			ms_fee = ?,
			sc_fee = ?,
			ln_fee = ?,
			marketer_commission_fee = ?,
			overpayment_fee = ?,
			hr_fee = ?,
            mentor_detail_fee = ?,
			hr_detail_fee = ?,
			marketer_gifts_fee = ?,
			closing_fee_for_office = ?,
			closing_fee_for_reward = ?,
			days = ?,
			notes = ?,
			notes_for_category = ?,
			is_itp = ?,
			is_ssp = ?,
			paid_at = ?,
			allocated_at = ?,
			mentor_detail_fee_used = CASE WHEN ? THEN NULL ELSE mentor_detail_fee_used END,
			notes_for_fund_distributions = CASE WHEN ? THEN NULL ELSE notes_for_fund_distributions END,
			updated_at = NOW()
		WHERE
			(id = ? OR parent_id = ?)
			AND deleted_at IS NULL
	`

	// specify timezone
	loc, err := time.LoadLocation("Asia/Makassar")
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to load location")
		return err
	}

	// Combine date and time strings, then parse as timestamp
	paidAtDateTime := req.PaidAt + " " + req.PaidAtTime
	allocatedAtDateTime := req.AllocatedAt + " " + req.AllocatedAtTime

	// parse date
	parsedPaidAt, err := time.ParseInLocation("2006-01-02 15:04:05", paidAtDateTime, loc)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to parse paid_at")
		return err
	}

	parsedAllocatedAt, err := time.ParseInLocation("2006-01-02 15:04:05", allocatedAtDateTime, loc)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("failed to parse allocated_at")
		return err
	}

	// Feature-fee columns are NOT NULL DEFAULT 0; coalesce nil pointers to 0
	// so an explicit NULL never violates the constraint.
	fees := entity.FeatureFeeValuesFromPointers(req.FeatureFees)

	_, err = tx.ExecContext(ctx, tx.Rebind(query),
		req.LecturerId, req.MarketerId,
		program.Name, program.PricePerMeeting, program.FullFee, programAcquisitionRights, req.ProgramFee, req.AdministrationFee, req.AdministrationInCommission, req.FLFee, req.NLFee,
		fees.PCFee, fees.MTFee, fees.CLFee, fees.MSFee, fees.SCFee, fees.LNFee,
		req.MarketerCommissionFee, req.OverpaymentFee,
		req.HRFee,
		mentorDetailFee,
		hrDetailFee,
		req.MarketerGiftsFee,
		req.ClosingFeeForOffice, req.ClosingFeeForReward, pq.Array(req.Days), req.Notes, req.NotesForCategory,
		req.IsITP, req.IsSSP,
		parsedPaidAt.Format(time.RFC3339), parsedAllocatedAt.Format(time.RFC3339),
		shouldResetFees, // reset mentor_detail_fee_used
		shouldResetFees, // reset notes_for_fund_distributions
		req.ID,          // for id = ?
		req.ID,          // for parent_id = ?
	)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to update data")
		return err
	}
	return nil
}

func (r *reportRepo) updateRegistrationAdditionalStudents(ctx context.Context, tx *sqlx.Tx, req *entity.UpdateRegistrationReq) error {
	ctx, span := tracing.StartSpan(ctx, "repo.updateRegistrationAdditionalStudents")
	defer span.End()
	query := `
		DELETE FROM pr_additional_students WHERE pr_id = ?
	`
	_, err := tx.ExecContext(ctx, tx.Rebind(query), req.ID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to delete additional students")
		return err
	}

	for _, item := range req.Students {
		query = `
			INSERT INTO pr_additional_students (
				id, pr_id, student_id, name
			) VALUES (?, ?, ?, ?)
		`

		_, err = tx.ExecContext(ctx, tx.Rebind(query),
			ulid.Make().String(), req.ID, item.StudentID, item.Name,
		)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to insert additional students")
			return err
		}
	}
	return nil
}

func (r *reportRepo) processTemplatePropagation(ctx context.Context, tx *sqlx.Tx, currentReg *entity.GetRegistrationResp, req *entity.UpdateRegistrationReq) error {
	ctx, span := tracing.StartSpan(ctx, "repo.processTemplatePropagation")
	defer span.End()

	// Check if core template fields (lecturer_id, program_id, student_id) have changed
	// If any of these fields changed, create a new template
	// If none changed, update the existing template
	currentTemplate, err := r.GetTemplate(ctx, &entity.GetTemplateReq{
		ID: currentReg.TemplateID,
	})
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to get template core fields")
		return err
	}

	if err := r.validateTemplateModification(currentTemplate, req); err != nil {
		return err
	}

	if r.requiresNewTemplateStrategy(currentTemplate, req) {
		return r.executeNewTemplateMigration(ctx, tx, currentReg.TemplateID, req)
	}

	return r.executeUpdateExistingTemplate(ctx, tx, currentReg.TemplateID, req)
}

func (r *reportRepo) validateTemplateModification(currentTemplate *entity.GetTemplateResp, req *entity.UpdateRegistrationReq) error {
	changeLecturer := currentTemplate.LecturerId != nil && req.LecturerId != nil && *currentTemplate.LecturerId != *req.LecturerId
	if changeLecturer {
		return errmsg.NewCustomErrors(http.StatusUnprocessableEntity).SetMessage("Tidak dapat mengubah mentor atau sudah ada registrasi yang menggunakan mentor tersebut, silahkan buat bank data baru")
	}
	return nil
}

func (r *reportRepo) requiresNewTemplateStrategy(currentTemplate *entity.GetTemplateResp, req *entity.UpdateRegistrationReq) bool {
	// lecturer_id is changed from NULL to non-NULL
	if (currentTemplate.LecturerId == nil && req.LecturerId != nil) ||
		// lecturer_id is changed from non-NULL to NULL
		(currentTemplate.LecturerId != nil && req.LecturerId == nil) {
		return true
	}
	return false
}

func (r *reportRepo) executeNewTemplateMigration(ctx context.Context, tx *sqlx.Tx, oldTemplateID string, req *entity.UpdateRegistrationReq) error {
	ctx, span := tracing.StartSpan(ctx, "repo.executeNewTemplateMigration")
	defer span.End()

	program, err := r.fetchProgramDetails(ctx, tx, req.ProgramId)
	if err != nil {
		return err
	}

	newTemplateId, err := r.createRegistrationTemplate(ctx, tx, req, program)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to create new template")
		return err
	}

	// update all registrations that using old template to use new template_id
	err = r.migrateRegistrationsToNewTemplate(ctx, tx, oldTemplateID, newTemplateId, req, program)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to update registrations template_id")
		return err
	}

	// Delete old template
	err = r.archiveTemplate(ctx, tx, oldTemplateID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to delete old template")
		return err
	}
	return nil
}

func (r *reportRepo) migrateRegistrationsToNewTemplate(ctx context.Context, tx *sqlx.Tx, oldTemplateID, newTemplateID string, req *entity.UpdateRegistrationReq, program *programDetails) error {
	ctx, span := tracing.StartSpan(ctx, "repo.migrateRegistrationsToNewTemplate")
	defer span.End()

	var multiplier int64 = 1
	if req.IsITP || req.IsSSP {
		multiplier = entity.UpgradeMultiplier
	}
	programAcquisitionRights := multiplier * program.AcquisitionRights
	hrDetailFee := 40000 * programAcquisitionRights
	mentorDetailFee := req.HRFee - float64(hrDetailFee)

	query := `
		UPDATE program_registrations SET
			template_id = ?,
			lecturer_id = ?,
			marketer_id = ?,
			program_name = ?,
			program_fee_per_meeting = ?,
			full_fee = ?,
			program_acquisition_rights = ?,
			program_fee = ?,
			administration_fee = ?,
			administration_in_commission = ?,
			foreign_learning_fee = ?,
			night_learning_fee = ?,
			pc_fee = ?,
			mt_fee = ?,
			cl_fee = ?,
			ms_fee = ?,
			sc_fee = ?,
			ln_fee = ?,
			marketer_commission_fee = ?,
			overpayment_fee = ?,
			hr_fee = ?,
			mentor_detail_fee = ?,
			hr_detail_fee = ?,
			marketer_gifts_fee = ?,
			closing_fee_for_office = ?,
			closing_fee_for_reward = ?,
			days = ?,
			notes = ?,
			is_itp = ?,
			is_ssp = ?,
			updated_at = NOW()
		WHERE
			template_id = ?
			AND deleted_at IS NULL
	`
	// Feature-fee columns are NOT NULL DEFAULT 0; coalesce nil pointers to 0
	// so an explicit NULL never violates the constraint.
	fees := entity.FeatureFeeValuesFromPointers(req.FeatureFees)

	_, err := tx.ExecContext(ctx, tx.Rebind(query),
		newTemplateID,
		req.LecturerId, req.MarketerId,
		program.Name,
		program.PricePerMeeting,
		program.FullFee,
		programAcquisitionRights,
		req.ProgramFee,
		req.AdministrationFee, req.AdministrationInCommission,
		req.FLFee,
		req.NLFee,
		fees.PCFee, fees.MTFee, fees.CLFee, fees.MSFee, fees.SCFee, fees.LNFee,
		program.replacementCommission(req),
		req.OverpaymentFee,
		req.HRFee,
		mentorDetailFee,
		hrDetailFee,
		req.MarketerGiftsFee,
		req.ClosingFeeForOffice,
		req.ClosingFeeForReward,
		pq.Array(req.Days),
		req.Notes,
		req.IsITP, req.IsSSP,
		oldTemplateID,
	)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("oldTemplateID", oldTemplateID).Msgf("failed to update registrations template_id")
		return err
	}
	return nil
}

func (r *reportRepo) createRegistrationTemplate(ctx context.Context, tx *sqlx.Tx, req *entity.UpdateRegistrationReq, program *programDetails) (string, error) {
	ctx, span := tracing.StartSpan(ctx, "repo.createRegistrationTemplate")
	defer span.End()

	newTemplateId := ulid.Make().String()
	query := `
		INSERT INTO program_registration_templates (
			id,
			user_id,
			program_id,
			lecturer_id,
			marketer_id,
			student_id,
			days,
			notes,
			program_fee,
			program_fee_per_meeting,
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
			marketer_gifts_fee,
			closing_fee_for_office,
			closing_fee_for_reward
		) VALUES (
			?, ?, ?, ?, ?, ?, ?, ?, ?,
			?,
			?, ?, ?, ?, ?,
			?,
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		)
	`

	// Feature-fee columns are NOT NULL DEFAULT 0; coalesce nil pointers to 0
	// so an explicit NULL never violates the constraint.
	fees := entity.FeatureFeeValuesFromPointers(req.FeatureFees)

	_, err := tx.ExecContext(ctx, tx.Rebind(query),
		newTemplateId, req.UserID, req.ProgramId, req.LecturerId, req.MarketerId, req.StudentId,
		pq.Array(req.Days), req.Notes, req.ProgramFee,
		program.PricePerMeeting,
		req.AdministrationFee, req.AdministrationInCommission, req.FLFee, req.NLFee, req.IsITP, req.IsSSP,
		fees.PCFee, fees.MTFee, fees.CLFee, fees.MSFee, fees.SCFee, fees.LNFee,
		program.replacementCommission(req),
		req.OverpaymentFee, req.HRFee, req.MarketerGiftsFee,
		req.ClosingFeeForOffice, req.ClosingFeeForReward,
	)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to create new template")
		return newTemplateId, err
	}

	// Insert additional students for new template
	for _, item := range req.Students {
		query = `
			INSERT INTO prt_additional_students (
				id, prt_id, student_id, name
			) VALUES (?, ?, ?, ?)
		`

		_, err = tx.ExecContext(ctx, tx.Rebind(query),
			ulid.Make().String(), newTemplateId, item.StudentID, item.Name,
		)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to insert additional students into new template")
			return newTemplateId, err
		}
	}

	// Update registration to use new template_id
	query = `
		UPDATE program_registrations SET
			template_id = ?
		WHERE
			id = ?
			AND deleted_at IS NULL
	`
	_, err = tx.ExecContext(ctx, tx.Rebind(query), newTemplateId, req.ID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to update registration template_id")
		return newTemplateId, err
	}

	return newTemplateId, nil
}

func (r *reportRepo) executeUpdateExistingTemplate(ctx context.Context, tx *sqlx.Tx, templateID string, req *entity.UpdateRegistrationReq) error {
	ctx, span := tracing.StartSpan(ctx, "repo.executeUpdateExistingTemplate")
	defer span.End()
	// Update existing template
	// Only update fields that exist in program_registration_templates table
	// Skip fields like notes_for_category which only exist in program_registrations
	query := `
		UPDATE program_registration_templates SET
			program_id = ?,
			lecturer_id = ?,
			marketer_id = ?,
			student_id = ?,
			program_fee_per_meeting = (SELECT price_per_meeting FROM programs WHERE id = ?),
			program_fee = ?,
			administration_fee = ?,
			administration_in_commission = ?,
			foreign_learning_fee = ?,
			night_learning_fee = ?,
			pc_fee = ?,
			mt_fee = ?,
			cl_fee = ?,
			ms_fee = ?,
			sc_fee = ?,
			ln_fee = ?,
			marketer_commission_fee = ?,
			overpayment_fee = ?,
			hr_fee = ?,
			marketer_gifts_fee = ?,
			closing_fee_for_office = ?,
			closing_fee_for_reward = ?,
			days = ?,
			notes = ?,
			is_itp = ?,
			is_ssp = ?,
			updated_at = NOW()
		WHERE
			id = ?
			AND deleted_at IS NULL
	`

	// Feature-fee columns are NOT NULL DEFAULT 0; coalesce nil pointers to 0
	// so an explicit NULL never violates the constraint.
	fees := entity.FeatureFeeValuesFromPointers(req.FeatureFees)

	_, err := tx.ExecContext(ctx, tx.Rebind(query),
		req.ProgramId, req.LecturerId, req.MarketerId, req.StudentId,
		req.ProgramId, req.ProgramFee, req.AdministrationFee, req.AdministrationInCommission, req.FLFee, req.NLFee,
		fees.PCFee, fees.MTFee, fees.CLFee, fees.MSFee, fees.SCFee, fees.LNFee,
		req.MarketerCommissionFee, req.OverpaymentFee, req.HRFee, req.MarketerGiftsFee,
		req.ClosingFeeForOffice, req.ClosingFeeForReward, pq.Array(req.Days), req.Notes,
		req.IsITP, req.IsSSP,
		templateID,
	)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to update template data")
		return err
	}

	query = `
		DELETE FROM prt_additional_students WHERE prt_id = ?
	`
	_, err = tx.ExecContext(ctx, tx.Rebind(query), templateID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to delete additional students from template")
		return err
	}

	for _, item := range req.Students {
		query = `
			INSERT INTO prt_additional_students (
				id, prt_id, student_id, name
			) VALUES (?, ?, ?, ?)
		`

		_, err = tx.ExecContext(ctx, tx.Rebind(query),
			ulid.Make().String(), templateID, item.StudentID, item.Name,
		)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Any("req", req).Msgf("failed to insert additional students into template")
			return err
		}
	}
	return nil
}

func (r *reportRepo) archiveTemplate(ctx context.Context, tx *sqlx.Tx, templateID string) error {
	ctx, span := tracing.StartSpan(ctx, "repo.archiveTemplate")
	defer span.End()

	// Delete old template
	query := `
		UPDATE program_registration_templates SET
			deleted_at = NOW()
		WHERE
			id = ?
			AND deleted_at IS NULL
	`
	_, err := tx.ExecContext(ctx, tx.Rebind(query), templateID)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Any("templateID", templateID).Msgf("failed to delete old template")
		return err
	}
	return nil
}
