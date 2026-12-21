package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Key struct {
	Source    string `json:"source"`
	EventType string `json:"event_type"`
	ActionKey string `json:"action_key"`
}

type ImportEntry struct {
	Key
	ModuleCode   string          `json:"module_code"`
	MenuCode     string          `json:"menu_code"`
	ActionName   string          `json:"action_name"`
	DisplayKey   string          `json:"display_key"`
	DisplayRules json.RawMessage `json:"display_rules"`
	Enabled      bool            `json:"enabled"`
}

type ImportResult struct {
	Key
	CatalogID int64 `json:"catalog_id,string"`
	Inserted  bool  `json:"inserted"`
	Enabled   bool  `json:"enabled"`
}

var sourcePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func ReadEntries(input io.Reader) ([]ImportEntry, error) {
	var document struct {
		Entries []ImportEntry `json:"entries"`
	}
	decoder := json.NewDecoder(input)
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return nil, errors.New("expected exactly one JSON document")
	}
	if len(document.Entries) == 0 {
		return nil, errors.New("entries must be nonempty")
	}
	if err := ValidateEntries(document.Entries); err != nil {
		return nil, err
	}
	return document.Entries, nil
}

func ValidateEntries(entries []ImportEntry) error {
	if len(entries) == 0 || len(entries) > 100 {
		return errors.New("entries must contain 1 to 100 items")
	}
	seen := make(map[Key]bool, len(entries))
	for i, e := range entries {
		if !sourcePattern.MatchString(e.Source) ||
			(e.EventType != "LOGIN" && e.EventType != "OPERATION" && e.EventType != "BEHAVIOR") ||
			strings.TrimSpace(e.ActionKey) == "" || strings.TrimSpace(e.ActionName) == "" ||
			len(e.ActionKey) > 128 || len(e.MenuCode) > 128 || len(e.ModuleCode) > 128 ||
			utf8.RuneCountInString(e.ActionName) > 255 || utf8.RuneCountInString(e.DisplayKey) > 255 ||
			strings.ContainsRune(e.ActionKey+e.ActionName+e.ModuleCode+e.MenuCode+e.DisplayKey, 0) {
			return fmt.Errorf("entries[%d]: invalid catalog fields", i)
		}
		if seen[e.Key] {
			return fmt.Errorf("entries[%d]: duplicate catalog key %+v", i, e.Key)
		}
		seen[e.Key] = true
		if len(e.DisplayRules) == 0 {
			entries[i].DisplayRules = json.RawMessage(`{}`)
		} else {
			var rules map[string]json.RawMessage
			if err := json.Unmarshal(e.DisplayRules, &rules); err != nil || rules == nil {
				return fmt.Errorf("entries[%d]: display_rules must be an object", i)
			}
		}
	}
	return nil
}
