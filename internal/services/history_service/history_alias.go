package historyservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

// RenameHistory stores a display-name override without changing the history
// files or the cached entry offsets. An empty override clears an embedded name.
func (s *HistoryService) RenameHistory(ctx context.Context, key, alias string) (*proxyservice.HistoryMetadata, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateHistoryPathKey(key); err != nil {
		return nil, err
	}
	alias = strings.TrimSpace(alias)
	if utf8.RuneCountInString(alias) > 120 {
		return nil, errors.New("history name exceeds 120 characters")
	}
	if s.db == nil {
		return nil, errors.New("history name storage is unavailable")
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.proxyService != nil && s.proxyService.CurrentHistoryKey() == key {
		return nil, errors.New("cannot rename the active capture as a saved history")
	}
	s.mu.RLock()
	_, exists := s.histories[key]
	s.mu.RUnlock()
	if !exists {
		return nil, fmt.Errorf("history not found: %s", key)
	}
	directory, err := getHistoryStoragePath()
	if err != nil {
		return nil, err
	}
	metadata, err := loadHistoryMetadata(directory, key)
	if err != nil {
		return nil, err
	}
	if metadata.Key != key {
		return nil, fmt.Errorf("history %s has mismatched metadata key %q", key, metadata.Key)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO history_aliases(history_key, alias, updated_at)
		VALUES(?, ?, ?) ON CONFLICT(history_key) DO UPDATE SET alias=excluded.alias, updated_at=excluded.updated_at`,
		key, alias, time.Now().UnixMicro()); err != nil {
		return nil, fmt.Errorf("save history name: %w", err)
	}
	metadata.Alias = alias
	return metadata, nil
}

func (s *HistoryService) historyAliases() (map[string]string, error) {
	if s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT history_key, alias FROM history_aliases`)
	if err != nil {
		return nil, fmt.Errorf("read history names: %w", err)
	}
	defer rows.Close()
	aliases := make(map[string]string)
	for rows.Next() {
		var key, alias string
		if err := rows.Scan(&key, &alias); err != nil {
			return nil, fmt.Errorf("read history name: %w", err)
		}
		aliases[key] = alias
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read history names: %w", err)
	}
	return aliases, nil
}

// Call only after all managed files for key have been deleted, under storageMu.
func (s *HistoryService) deleteHistoryAlias(key string) error {
	if s.db == nil {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM history_aliases WHERE history_key=?`, key); err != nil {
		return fmt.Errorf("delete history name %s: %w", key, err)
	}
	return nil
}

// A successful directory scan supplies all on-disk keys, including unreadable
// and unsupported versions, plus the active capture. Never prune after recovery
// errors, when a missing canonical file may still have a recoverable backup.
func (s *HistoryService) pruneHistoryAliases(keys []string) error {
	if s.db == nil {
		return nil
	}
	encoded, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	// One JSON parameter avoids SQLite's bind-parameter limit for large lists.
	if _, err := s.db.Exec(`DELETE FROM history_aliases WHERE history_key NOT IN (SELECT value FROM json_each(?))`, string(encoded)); err != nil {
		return fmt.Errorf("prune history names: %w", err)
	}
	return nil
}
