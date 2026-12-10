package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
)

// SaveMessageReceipt returns the persisted payload with only the message IDs
// whose receipts are new. A nil payload means there is nothing to publish.
func (s *Store) SaveMessageReceipt(ctx context.Context, id, instanceID, timestamp string, data map[string]any) (map[string]any, error) {
	if id == "" || instanceID == "" {
		return nil, errors.New("receipt event identity is required")
	}
	ids, _ := data["ids"].([]string)
	if len(ids) == 0 {
		return nil, nil
	}
	encodedIDs, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	occurredAt, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		occurredAt = now
	}
	chat, _ := data["chat"].(string)
	sender, _ := data["from"].(string)
	alternate, _ := data["chatAlt"].(string)
	receiptType, _ := data["type"].(string)
	fromMe, _ := data["fromMe"].(bool)
	confirmed, _ := data["deliveryConfirmed"].(bool)
	if sender == chat && strings.HasSuffix(chat, "@"+types.HiddenUserServer) &&
		strings.HasSuffix(alternate, "@"+types.DefaultUserServer) {
		chat, sender = alternate, alternate
	}
	var retryAt int64
	if receiptType == string(types.ReceiptTypeRetry) {
		// A later retry can report a new decryption failure.
		retryAt = occurredAt.UnixMilli()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
INSERT INTO message_receipt_keys
    (instance_id, chat, sender, receipt_type, from_me, delivery_confirmed, retry_at, message_id, event_id)
SELECT ?, ?, ?, ?, ?, ?, ?, value, ? FROM json_each(?) WHERE value != ''
ON CONFLICT(instance_id, chat, sender, receipt_type, from_me, delivery_confirmed, retry_at, message_id)
DO NOTHING RETURNING message_id`, instanceID, chat, sender, receiptType, fromMe, confirmed, retryAt, id, string(encodedIDs))
	if err != nil {
		return nil, fmt.Errorf("register message receipt keys: %w", err)
	}
	defer rows.Close()
	claimed := make(map[string]struct{}, len(ids))
	for rows.Next() {
		var messageID string
		if err := rows.Scan(&messageID); err != nil {
			return nil, err
		}
		claimed[messageID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(claimed) == 0 {
		return nil, nil
	}

	newIDs := make([]string, 0, len(claimed))
	for _, messageID := range ids {
		if _, ok := claimed[messageID]; ok {
			newIDs = append(newIDs, messageID)
			delete(claimed, messageID)
		}
	}
	payload := maps.Clone(data)
	payload["ids"] = newIDs
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode message receipt: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO activity_events (id, instance_id, event, occurred_at, data_json, created_at)
VALUES (?, ?, 'message.receipt', ?, ?, ?)`, id, instanceID, occurredAt.UnixMilli(), string(raw), now.UnixMilli()); err != nil {
		return nil, fmt.Errorf("save message receipt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit message receipt: %w", err)
	}
	return payload, nil
}
