package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

const (
	syncFetchBatchSize   = 25
	syncFetchMaxAttempts = 3
)

var syncRetryBaseDelay = 250 * time.Millisecond

type syncRawEntry struct {
	id  string
	raw []byte
	err error
}

func listForSync(ctx context.Context, drv driver.Driver, query schema.SearchQuery) ([]schema.MessageMetaSummary, int, error) {
	var lastErr error
	for attempt := 1; attempt <= syncFetchMaxAttempts; attempt++ {
		items, err := drv.List(ctx, query)
		if err == nil {
			return items, attempt - 1, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, attempt - 1, ctxErr
		}
		lastErr = err
		if !isRetryableSyncError(err) || attempt == syncFetchMaxAttempts {
			return nil, attempt - 1, err
		}
		if err := waitForSyncRetry(ctx, attempt); err != nil {
			return nil, attempt - 1, err
		}
	}
	return nil, syncFetchMaxAttempts - 1, lastErr
}

func fetchSyncBatch(ctx context.Context, drv driver.Driver, ids []string) ([]syncRawEntry, int, error) {
	if len(ids) == 0 {
		return nil, 0, nil
	}

	final := make(map[string]syncRawEntry, len(ids))
	pending := append([]string(nil), ids...)
	retryCount := 0

	for attempt := 1; attempt <= syncFetchMaxAttempts && len(pending) > 0; attempt++ {
		bulk, callErr := fetchSyncAttempt(ctx, drv, pending)
		if callErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, retryCount, ctxErr
			}
			if !isRetryableSyncError(callErr) || attempt == syncFetchMaxAttempts {
				return nil, retryCount, callErr
			}
			retryCount++
			if err := waitForSyncRetry(ctx, attempt); err != nil {
				return nil, retryCount, err
			}
			continue
		}

		byID := make(map[string]driver.BulkMessage, len(bulk))
		for _, message := range bulk {
			if _, exists := byID[message.ID]; !exists {
				byID[message.ID] = message
			}
		}

		nextPending := make([]string, 0, len(pending))
		for _, id := range pending {
			message, ok := byID[id]
			if !ok {
				message = driver.BulkMessage{ID: id, Err: fmt.Errorf("bulk fetch returned no result for %s", id)}
			}
			entry := syncRawEntry{id: id, raw: message.Raw, err: message.Err}
			if entry.err != nil && isRetryableSyncError(entry.err) && attempt < syncFetchMaxAttempts {
				nextPending = append(nextPending, id)
				continue
			}
			final[id] = entry
		}

		pending = nextPending
		if len(pending) > 0 {
			retryCount++
			if err := waitForSyncRetry(ctx, attempt); err != nil {
				return nil, retryCount, err
			}
		}
	}

	entries := make([]syncRawEntry, 0, len(ids))
	allRetryableFailures := true
	var lastRetryableErr error
	for _, id := range ids {
		entry, ok := final[id]
		if !ok {
			entry = syncRawEntry{id: id, err: fmt.Errorf("fetch attempts exhausted for %s", id)}
		}
		if entry.err == nil || !isRetryableSyncError(entry.err) {
			allRetryableFailures = false
		} else {
			lastRetryableErr = entry.err
		}
		entries = append(entries, entry)
	}
	if allRetryableFailures {
		return entries, retryCount, fmt.Errorf("all %d message fetches failed after %d attempts: %w", len(entries), syncFetchMaxAttempts, lastRetryableErr)
	}
	return entries, retryCount, nil
}

func fetchSyncAttempt(ctx context.Context, drv driver.Driver, ids []string) ([]driver.BulkMessage, error) {
	if bulkFetcher, ok := drv.(driver.BulkFetcher); ok {
		return bulkFetcher.FetchRawBulk(ctx, ids)
	}

	results := make([]driver.BulkMessage, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := drv.FetchRaw(ctx, id)
		results = append(results, driver.BulkMessage{ID: id, Raw: raw, Err: err})
	}
	return results, nil
}

func fetchRawWithRetry(ctx context.Context, drv driver.Driver, id string) ([]byte, int, error) {
	var lastErr error
	for attempt := 1; attempt <= syncFetchMaxAttempts; attempt++ {
		raw, err := drv.FetchRaw(ctx, id)
		if err == nil {
			return raw, attempt - 1, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, attempt - 1, ctxErr
		}
		lastErr = err
		if !isRetryableSyncError(err) || attempt == syncFetchMaxAttempts {
			return nil, attempt - 1, err
		}
		if err := waitForSyncRetry(ctx, attempt); err != nil {
			return nil, attempt - 1, err
		}
	}
	return nil, syncFetchMaxAttempts - 1, lastErr
}

func isRetryableSyncError(err error) bool {
	if err == nil {
		return false
	}
	return !errors.Is(err, context.Canceled) &&
		!errors.Is(err, context.DeadlineExceeded) &&
		!errors.Is(err, driver.ErrMessageNotFound) &&
		!errors.Is(err, driver.ErrTransportNotConfigured) &&
		!errors.Is(err, driver.ErrDriverConfigInvalid) &&
		!errors.Is(err, driver.ErrAuthFailed)
}

func waitForSyncRetry(ctx context.Context, attempt int) error {
	delay := syncRetryBaseDelay
	for i := 1; i < attempt; i++ {
		delay *= 2
	}
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
