package store

import "testing"

// Deleting a parent row looks up its children by the foreign key: without an
// index every deleted row scans the whole child table. Retention deleting one
// large run then held the only database connection for 12 minutes.
func TestForeignKeysAreIndexed(t *testing.T) {
	s := openTestStore(t)
	rows, err := s.db.Query(`SELECT m.name,f."from" FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		WHERE m.type='table' AND NOT EXISTS (
			SELECT 1 FROM pragma_index_list(m.name) i, pragma_index_info(i.name) c WHERE c.seqno=0 AND c.name=f."from")`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		t.Errorf("foreign key %s.%s has no index", table, column)
	}
}
