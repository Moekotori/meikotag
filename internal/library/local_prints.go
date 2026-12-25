package library

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"

	"meikotag/internal/media"
)

// One fingerprint per library entry. A move, save, replacement or decoder
// schema change is a cache miss. Never hold a transaction while decoding.
const printVersion = 1

func (s *Store) CachedPrint(ctx context.Context, t media.Summary) ([]uint32, error) {
	if t.ID <= 0 {
		return nil, nil
	}
	var raw []byte
	e := s.db.QueryRowContext(ctx, `SELECT words FROM local_prints WHERE track_id=? AND path=? AND size=? AND modified=? AND file_key=? AND version=? AND length(words) BETWEEN 144 AND 4096`, t.ID, t.Path, t.Size, t.Modified, []byte(t.FileKey), printVersion).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if len(raw)%4 != 0 {
		return nil, nil
	}
	v := make([]uint32, len(raw)/4)
	for i := range v {
		v[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	return v, nil
}
func (s *Store) CachePrint(ctx context.Context, t media.Summary, words []uint32) error {
	if t.ID <= 0 {
		return nil
	}
	if len(words) > 1024 || len(words) < 36 {
		return errors.New("指纹长度无效")
	}
	data := make([]byte, len(words)*4)
	for i, v := range words {
		binary.LittleEndian.PutUint32(data[i*4:], v)
	}
	s.write.Lock()
	defer s.write.Unlock()
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO local_prints(track_id,path,file_key,size,modified,version,words)
 SELECT id,path,?,?,?,?,? FROM tracks WHERE id=? AND path=? AND (modified<0 OR (modified=? AND size=?))`, []byte(t.FileKey), t.Size, t.Modified, printVersion, data, t.ID, t.Path, t.Modified, t.Size)
	return err
}
