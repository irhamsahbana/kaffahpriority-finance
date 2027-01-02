package entity

import "github.com/lib/pq"

type GetRegistrationReq struct {
	UserID string `validate:"required,ulid"`

	ID string `params:"id" validate:"ulid"`
}

type GetRegistrationResp struct {
	ID                       string        `json:"id" db:"id"`
	TemplateID               string        `json:"template_id" db:"template_id"`
	ProgramID                string        `json:"program_id" db:"program_id"`
	MarketerID               string        `json:"marketer_id" db:"marketer_id"`
	LecturerID               *string       `json:"lecturer_id" db:"lecturer_id"`
	StudentID                string        `json:"student_id" db:"student_id"`
	StudentManagerID         string        `json:"student_manager_id" db:"student_manager_id"`
	StudentIdentifier        string        `json:"student_identifier" db:"student_identifier"`
	ProgramName              string        `json:"program_name" db:"program_name"`
	ProgramFee               float64       `json:"program_fee" db:"program_fee"`
	LecturerName             *string       `json:"lecturer_name" db:"lecturer_name"`
	StudentManagerName       string        `json:"student_manager_name" db:"student_manager_name"`
	MarketerName             string        `json:"marketer_name" db:"marketer_name"`
	StudentName              string        `json:"student_name" db:"student_name"`
	AdministrationFee        *float64      `json:"administration_fee" db:"administration_fee"`
	FLFee                    *float64      `json:"foreign_learning_fee" db:"foreign_learning_fee"`
	NLFee                    *float64      `json:"night_learning_fee" db:"night_learning_fee"`
	IsITP                    bool          `json:"is_itp" db:"is_itp"`
	IsSSP                    bool          `json:"is_ssp" db:"is_ssp"`
	FeatureFees
	ProgramMeetings          *int          `json:"program_meetings" db:"program_meetings"`
	InitialFee               *float64      `json:"initial_fee" db:"initial_fee"`
	IsFullFee                *bool         `json:"is_full_fee" db:"is_full_fee"`
	ProgramFeePerMeeting     *float64      `json:"program_fee_per_meeting" db:"program_fee_per_meeting"`
	FullFee                  *float64      `json:"full_fee" db:"full_fee"`
	MentorDetailFeeUsed      *float64      `json:"mentor_detail_fee_used" db:"mentor_detail_fee_used"`
	MarketerCommissionFee    float64       `json:"marketer_commission_fee" db:"marketer_commission_fee"`
	OverpaymentFee           *float64      `json:"overpayment_fee" db:"overpayment_fee"`
	HRFee                    float64       `json:"hr_fee" db:"hr_fee"`
	HRFeeForMentor           *float64      `json:"hr_fee_for_mentor" db:"hr_fee_for_mentor"`
	HRFeeForHR               *float64      `json:"hr_fee_for_hr" db:"hr_fee_for_hr"`
	MarketerGiftsFee         float64       `json:"marketer_gifts_fee" db:"marketer_gifts_fee"`
	ClosingFeeForOffice      *float64      `json:"closing_fee_for_office" db:"closing_fee_for_office"`
	ClosingFeeForReward      *float64      `json:"closing_fee_for_reward" db:"closing_fee_for_reward"`
	Profit                   float64       `json:"profit" db:"profit"`
	Notes                    *string       `json:"notes" db:"notes"`
	NotesForCategory         *string       `json:"notes_for_category" db:"notes_for_category"`
	Category                 string        `json:"category" db:"category"`
	Batch                    *string       `json:"batch" db:"batch"`
	IsPaid                   bool          `json:"is_paid" db:"is_paid"`
	Students                 []AddStudent  `json:"additional_students"`
	ProgramAcquisitionRights int           `json:"program_acquisition_rights" db:"program_acquisition_rights"`
	Days                     pq.Int64Array `json:"days" db:"days"`
	CreatedAt                string        `json:"created_at" db:"created_at"`
	UpdatedAt                string        `json:"updated_at" db:"updated_at"`
	PaidAt                   *string       `json:"paid_at" db:"paid_at"`
	AllocatedAt              *string       `json:"allocated_at" db:"allocated_at"`

	AdministrationInCommission *bool `json:"administration_in_commission" db:"administration_in_commission"`
}
