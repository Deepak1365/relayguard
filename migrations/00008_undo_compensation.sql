-- Undo compensation step UC-a: schema for cancelling and retracting side effects
-- when an event is undone (docs/undo-compensation-plan.md D4).
--
--   * kind 'undo_notice': a retraction of an earlier message (at most one per
--     inbox row, outbox_once unchanged). retracts_id points at the original row.
--   * status 'cancelled': an original that was never claimed (attempts = 0),
--     so nothing was sent. The CHECK below makes the database itself refuse to
--     cancel a claimed row or to cancel a retraction, even if the application
--     logic were wrong.
--
-- The database does not require a retraction and its original to share an
-- inbox row; outbox.Writer.EnqueueRetraction refuses that, and the chaos
-- checker reports it (outbox_bad_retraction, UC-c).
--
-- Constraint names (outbox_kind_check, outbox_status_check) are the ones
-- Postgres generated for 00007; they were read from \d outbox, not guessed.

-- +goose Up
ALTER TABLE outbox DROP CONSTRAINT outbox_kind_check;
ALTER TABLE outbox ADD CONSTRAINT outbox_kind_check
    CHECK (kind IN ('welcome_email', 'receipt_email', 'subscription_notice', 'undo_notice'));

ALTER TABLE outbox DROP CONSTRAINT outbox_status_check;
ALTER TABLE outbox ADD CONSTRAINT outbox_status_check
    CHECK (status IN ('pending', 'sent', 'dead', 'cancelled'));

-- UNIQUE: one retraction per original row.
ALTER TABLE outbox ADD COLUMN retracts_id BIGINT UNIQUE REFERENCES outbox(id);

ALTER TABLE outbox ADD CONSTRAINT outbox_retraction_shape
    CHECK ((kind = 'undo_notice') = (retracts_id IS NOT NULL));

ALTER TABLE outbox ADD CONSTRAINT outbox_cancel_unclaimed
    CHECK (status <> 'cancelled' OR (attempts = 0 AND kind <> 'undo_notice'));

-- +goose Down
-- Refuse instead of deleting: dropping these rows would destroy the record of
-- what undo cancelled or retracted.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM outbox WHERE kind = 'undo_notice' OR status = 'cancelled') THEN
        RAISE EXCEPTION 'cannot roll back 00008: outbox has undo_notice or cancelled rows';
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE outbox DROP CONSTRAINT outbox_cancel_unclaimed;
ALTER TABLE outbox DROP CONSTRAINT outbox_retraction_shape;
ALTER TABLE outbox DROP COLUMN retracts_id;

ALTER TABLE outbox DROP CONSTRAINT outbox_status_check;
ALTER TABLE outbox ADD CONSTRAINT outbox_status_check
    CHECK (status IN ('pending', 'sent', 'dead'));

ALTER TABLE outbox DROP CONSTRAINT outbox_kind_check;
ALTER TABLE outbox ADD CONSTRAINT outbox_kind_check
    CHECK (kind IN ('welcome_email', 'receipt_email', 'subscription_notice'));
