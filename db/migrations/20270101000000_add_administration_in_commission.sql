-- +goose Up
-- +goose StatementBegin
ALTER TABLE program_registration_templates ADD COLUMN IF NOT EXISTS administration_in_commission BOOLEAN;
ALTER TABLE program_registrations ADD COLUMN IF NOT EXISTS administration_in_commission BOOLEAN;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE program_registrations DROP COLUMN administration_in_commission;
ALTER TABLE program_registration_templates DROP COLUMN administration_in_commission;
-- +goose StatementEnd
