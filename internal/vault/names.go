package vault

// Names returns every record name that starts with prefix, sorted. Record
// names are stored in plaintext (only payloads are encrypted), so this is
// pure metadata access and needs no key rotation considerations.
//
// It exists for operator-facing cleanup (e.g. "reset stuck gift orders"),
// which must enumerate what it is about to delete instead of guessing keys.
func (v *Vault) Names(prefix string) ([]string, error) {
	rows, err := v.db.Query("SELECT name FROM secrets WHERE name LIKE ? ORDER BY name", prefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}
