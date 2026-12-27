package engine

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// StartMediaCleanup runs before sessions are restored, then sweeps hourly.
func (m *Manager) StartMediaCleanup(ctx context.Context) {
	if err := m.markLegacyStatusMedia(ctx); err != nil {
		slog.Error("failed to identify older status media", "error", err)
	}
	prune := func() {
		if err := m.store.PruneNativeSchedules(ctx, time.Now()); err != nil {
			slog.Error("failed to prune native schedules", "error", err)
		}
		removed, err := m.PruneReceivedMedia(time.Now())
		if err != nil {
			slog.Error("failed to prune received media", "error", err)
		} else if removed > 0 {
			slog.Info("old received media removed", "count", removed)
		}
	}
	prune()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				prune()
			}
		}
	}()
}

func (m *Manager) markLegacyStatusMedia(ctx context.Context) error {
	ids, err := m.store.ReceivedStatusIDs(ctx)
	if err != nil {
		return err
	}
	var firstErr error
	for instanceID, messages := range ids {
		for _, messageID := range messages {
			for _, key := range []string{messageID, thumbnailStorageID(messageID)} {
				_, path := m.receivedMediaPaths(instanceID, key)
				if err := markStatusFile(path, messageID); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

func markStatusFile(path, messageID string) error {
	metadata, err := readReceivedMediaMetadata(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if metadata.Status || metadata.MessageID != messageID {
		return nil
	}
	metadata.Status = true
	tmp, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := json.NewEncoder(tmp).Encode(metadata); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
