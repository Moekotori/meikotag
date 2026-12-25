package library

// Read the small preference table once, on the startup worker. No database
// handle is retained by the getter supplied to the window constructors.
func (s *Store) Preferences() (func(string) string, error) {
	values := make(map[string]string)
	lookup := func(key string) string { return values[key] }
	rows, err := s.db.Query("SELECT k,coalesce(v,'') FROM prefs")
	if err != nil {
		return lookup, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err = rows.Scan(&key, &value); err != nil {
			return lookup, err
		}
		values[key] = value
	}
	return lookup, rows.Err()
}
