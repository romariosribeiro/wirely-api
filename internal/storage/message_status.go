package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/types"
)

type MessageStatus struct {
	MessageID         string `json:"messageId"`
	Status            string `json:"status"`
	DeliveryConfirmed bool   `json:"deliveryConfirmed"`
	Chat              string `json:"chat,omitempty"`
	UpdatedAt         string `json:"updatedAt"`
}

type activityReceipt struct {
	Chat              string            `json:"chat"`
	ChatAlt           string            `json:"chatAlt"`
	Type              types.ReceiptType `json:"type"`
	FromMe            bool              `json:"fromMe"`
	DeliveryConfirmed bool              `json:"deliveryConfirmed"`
}

func (s *Store) GetMessageStatus(ctx context.Context, instanceID, messageID string) (MessageStatus, error) {
	result := MessageStatus{MessageID: messageID}
	var occurredAt int64
	err := s.db.QueryRowContext(ctx, `
SELECT occurred_at, COALESCE(json_extract(data_json, '$.chat'), '') FROM activity_events
WHERE instance_id = ? AND dedupe_key = ? AND (
  event = 'message.sent' OR (event IN ('message.updated', 'message.deleted') AND json_extract(data_json, '$.fromMe') = 1)
)
ORDER BY CASE event WHEN 'message.sent' THEN 0 ELSE 1 END, occurred_at DESC, created_at DESC LIMIT 1`, instanceID, messageID).Scan(&occurredAt, &result.Chat)
	if err == nil {
		result.Status = "sent"
		result.UpdatedAt = time.UnixMilli(occurredAt).UTC().Format(time.RFC3339Nano)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return MessageStatus{}, fmt.Errorf("get sent message status: %w", err)
	}
	statuses := map[string]MessageStatus{messageID: result}
	if err := s.applyMessageReceipts(ctx, instanceID, statuses, 0); err != nil {
		return MessageStatus{}, err
	}
	result = statuses[messageID]
	if result.Status == "" {
		return MessageStatus{}, ErrMessageStatusMissing
	}
	return result, nil
}

// applyMessageReceipts resolves a page of outgoing messages in one receipt query.
func (s *Store) applyMessageReceipts(ctx context.Context, instanceID string, statuses map[string]MessageStatus, since int64) error {
	if len(statuses) == 0 {
		return nil
	}
	ids := make([]string, 0, len(statuses))
	for id := range statuses {
		ids = append(ids, id)
	}
	encodedIDs, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT receipt_id.value, a.occurred_at, a.data_json
FROM activity_events AS a, json_each(a.data_json, '$.ids') AS receipt_id
WHERE a.instance_id = ? AND a.event = 'message.receipt' AND a.occurred_at >= ?
  AND receipt_id.value IN (SELECT value FROM json_each(?))
ORDER BY a.occurred_at DESC, a.created_at DESC`, instanceID, since, string(encodedIDs))
	if err != nil {
		return fmt.Errorf("get message receipts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, raw string
		var occurredAt int64
		if err := rows.Scan(&id, &occurredAt, &raw); err != nil {
			return fmt.Errorf("scan message receipt: %w", err)
		}
		var receipt activityReceipt
		if err := json.Unmarshal([]byte(raw), &receipt); err != nil {
			return fmt.Errorf("decode message receipt: %w", err)
		}
		current := statuses[id]
		if current.Chat != "" && current.Chat != receipt.Chat && current.Chat != receipt.ChatAlt {
			continue
		}
		status := receipt.status()
		if messageStatusRank(status) <= messageStatusRank(current.Status) {
			continue
		}
		current.Status = status
		current.DeliveryConfirmed = status == "delivered" || status == "read" || status == "played"
		current.UpdatedAt = time.UnixMilli(occurredAt).UTC().Format(time.RFC3339Nano)
		if current.Chat == "" {
			current.Chat = receipt.Chat
		}
		statuses[id] = current
	}
	return rows.Err()
}

func (r activityReceipt) status() string {
	if r.Type == types.ReceiptTypeSender {
		return "sent"
	}
	if r.FromMe {
		return ""
	}
	switch r.Type {
	case types.ReceiptTypeRetry, types.ReceiptTypeServerError:
		return string(r.Type)
	case types.ReceiptTypeDelivered, types.ReceiptTypeRead, types.ReceiptTypePlayed:
		if r.DeliveryConfirmed {
			if r.Type == types.ReceiptTypeDelivered {
				return "delivered"
			}
			return string(r.Type)
		}
	}
	return ""
}

func messageStatusRank(status string) int {
	switch status {
	case "played":
		return 5
	case "read":
		return 4
	case "delivered":
		return 3
	case "retry", "server-error":
		return 2
	case "sent":
		return 1
	default:
		return 0
	}
}
