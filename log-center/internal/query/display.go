package query

import (
	"bytes"
	"encoding/json"
	"strings"
)

type Display struct {
	Key  string         `json:"key"`
	Args map[string]any `json:"args"`
}

func buildDisplay(event Event, key string, rawRules json.RawMessage) *Display {
	var rules struct {
		Status *struct {
			Path      string            `json:"path"`
			Values    map[string]string `json:"values"`
			ChangeKey string            `json:"changeKey"`
			SetKey    string            `json:"setKey"`
		} `json:"status"`
	}
	_ = json.Unmarshal(rawRules, &rules)
	actor := event.ActorAccount
	if actor == "" {
		actor = event.ActorID
	}
	if actor == "" {
		var login struct {
			Account string `json:"account"`
		}
		_ = json.Unmarshal(event.Login, &login)
		actor = login.Account
	}
	args := map[string]any{"actor": actor}
	if status := rules.Status; status != nil {
		if after, ok := snapshotStatus(event.AfterSnapshot, status.Path, status.Values); ok {
			args["newStatus"] = after
			if before, ok := snapshotStatus(event.BeforeSnapshot, status.Path, status.Values); ok {
				args["oldStatus"] = before
				if status.ChangeKey != "" {
					key = status.ChangeKey
				}
			} else if status.SetKey != "" {
				key = status.SetKey
			}
		}
	}
	if key == "" {
		return nil
	}
	return &Display{Key: key, Args: args}
}

func snapshotStatus(snapshot json.RawMessage, path string, values map[string]string) (any, bool) {
	if path != "" {
		for _, field := range strings.Split(path, ".") {
			var object map[string]json.RawMessage
			if json.Unmarshal(snapshot, &object) != nil {
				return nil, false
			}
			snapshot = object[field]
		}
	}
	snapshot = bytes.TrimSpace(snapshot)
	var number json.Number
	if len(snapshot) == 0 || snapshot[0] == '"' || json.Unmarshal(snapshot, &number) != nil || number == "" {
		return nil, false
	}
	if key := values[number.String()]; key != "" {
		return key, true
	}
	value, err := number.Float64()
	return value, err == nil
}
