package store

// RequeueMetadata sends items back to the metadata agent: every one with
// all, else those it found nothing for (or only local data) and, with
// unlocked, every one not matched by hand. kind ("" for any) narrows it.
func (s *Store) RequeueMetadata(kind string, all, unlocked bool) error {
	_, err := s.db.Exec(`UPDATE items SET meta_status=? WHERE (? OR meta_status IN (?,?) OR (? AND meta_locked=0)) AND (?='' OR kind=?)`,
		MetaPending, all, MetaNotFound, MetaLocal, unlocked, kind, kind)
	return err
}

// DeleteLibraryItems removes a library's items, for a rescan to build them
// again (its type changed).
func (s *Store) DeleteLibraryItems(libID int64) error {
	_, err := s.db.Exec(`DELETE FROM items WHERE library_id=?`, libID)
	return err
}

// EpisodeIDs lists the episodes below a show or season.
func (s *Store) EpisodeIDs(id int64) ([]int64, error) {
	return queryAll(s.db, scanOne[int64], `SELECT id FROM items WHERE kind='episode' AND (parent_id=? OR show_id=?)`, id, id)
}

// ItemTitles lists every title and original title in the library.
func (s *Store) ItemTitles() ([]string, error) {
	return queryAll(s.db, scanOne[string], `SELECT title FROM items UNION SELECT original_title FROM items WHERE original_title != ''`)
}
