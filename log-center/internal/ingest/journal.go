package ingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"

	"github.com/segmentio/kafka-go"
)

type delivery struct {
	message     kafka.Message
	fingerprint [32]byte
	event       row
	rejection   string
}

func parseDelivery(message kafka.Message) delivery {
	d := delivery{message: message, fingerprint: sha256.Sum256(message.Value)}
	r, keep, err := decode(message)
	switch {
	case err != nil:
		d.rejection = "invalid_envelope"
	case !keep:
		d.rejection = "unsupported_event_type"
	default:
		d.event = r
	}
	return d
}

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
