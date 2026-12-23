// 本文件负责摄取批次的目录匹配与事件补充。
package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"oa.98ent.com/p9/log-center/internal/catalog"
)

// resolve 批量查询审计目录，补充分类和目标字段，并标记无法入库的事件。
func (c *Consumer) resolve(ctx context.Context, batch []delivery) error {
	ids := make([]int64, 0, len(batch))
	seen := make(map[int64]bool)
	for _, d := range batch {
		id := d.event.EventID
		if id > 0 && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	existing := make(map[int64]bool)
	if len(ids) != 0 {
		var err error
		existing, err = c.journal.existing(ctx, ids)
		if err != nil {
			return err
		}
	}
	seen = make(map[int64]bool)
	ids = ids[:0]
	for _, d := range batch {
		id := d.event.CatalogID
		if d.rejection == "" && !existing[d.event.EventID] && id > 0 && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	var entries map[int64]catalog.Entry
	if len(ids) > 0 {
		var err error
		entries, err = c.directory.Lookup(ctx, ids)
		if err != nil {
			return err
		}
	}
	byAction := make(map[catalog.ActionRef]catalog.Entry)
	for _, entry := range entries {
		byAction[catalog.ActionRef{Source: entry.Source, ActionKey: entry.ActionKey}] = entry
	}
	var refs []catalog.ActionRef
	seenActions := make(map[catalog.ActionRef]bool)
	for _, d := range batch {
		r := d.event
		if d.rejection != "" || existing[r.EventID] || r.CatalogID != 0 || r.CatalogAction == "" {
			continue
		}
		ref := catalog.ActionRef{Source: r.Source, ActionKey: r.CatalogAction}
		if _, ok := byAction[ref]; !ok && !seenActions[ref] {
			seenActions[ref] = true
			refs = append(refs, ref)
		}
	}
	if len(refs) > 0 {
		loader, ok := c.directory.(catalog.ActionLoader)
		if !ok {
			return errors.New("catalog action lookup unavailable")
		}
		loaded, err := loader.LookupActions(ctx, refs)
		if err != nil {
			return err
		}
		for ref, entry := range loaded {
			byAction[ref] = entry
		}
	}

	for i := range batch {
		d := &batch[i]
		r := &d.event
		if d.rejection != "" {
			continue
		}
		if existing[r.EventID] {
			// 由首写记录处理重放，保留事件原有的目录信息。
			continue
		}
		if r.CatalogID > 0 || r.CatalogAction != "" {
			entry, ok := entries[r.CatalogID]
			if r.CatalogID == 0 {
				entry, ok = byAction[catalog.ActionRef{Source: r.Source, ActionKey: r.CatalogAction}]
			}
			if !ok || !entry.Enabled || entry.Source != r.Source || entry.EventType != r.EventType ||
				(r.CatalogAction != "" && entry.ActionKey != r.CatalogAction) {
				d.rejection = "catalog_mismatch"
				continue
			}
			r.Classification = &entry.Classification
			r.Classification.DescriptionKey = r.DescriptionKey
			r.ActionKey, r.MenuCode, r.ModuleCode = optionalCode(entry.ActionKey), optionalCode(entry.MenuCode), optionalCode(entry.ModuleCode)
		}
		c.settings.Enrichment.apply(r)
		if r.Classification != nil && !r.applyTargetRule() {
			d.rejection = "invalid_catalog_ingest_rule"
			continue
		}
		for _, field := range []*json.RawMessage{&r.Payload, &r.BeforeSnapshot, &r.AfterSnapshot} {
			if bytes.Equal(*field, []byte("null")) {
				*field = nil
			}
		}
		if !validStorage(*r) {
			d.rejection = "invalid_storage_fields"
		}
	}
	return nil
}
