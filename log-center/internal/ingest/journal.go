// 本文件负责持久化审计事件原文的解码。
package ingest

import (
	"bytes"
	"encoding/json"
)

// unmarshalJournalEvent 从持久化快照恢复事件，并兼容旧的 JSON null 表示。
func unmarshalJournalEvent(raw []byte, event *row) error {
	if err := json.Unmarshal(raw, event); err != nil {
		return err
	}
	for _, field := range []*json.RawMessage{&event.Payload, &event.BeforeSnapshot, &event.AfterSnapshot} {
		if bytes.Equal(*field, []byte("null")) {
			*field = nil
		}
	}
	return nil
}
