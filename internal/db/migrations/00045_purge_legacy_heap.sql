-- +goose Up

-- The pre-review Bookheap workflow is gone. Legacy staged rows (everything that
-- predates the review queue) are dropped; their files stay in the heap folder
-- and are reported as orphans by maintenance.
DELETE FROM bookheap_items WHERE approval_state = 'legacy';

-- +goose Down

-- Data restoration is impossible by design.
