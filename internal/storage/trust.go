package storage

// Trust for a checkout. The skills, agent profiles, quality suites, hooks
// and servers a repository defines are not the person's own decision, so
// none of them load until they have said so. The answer is keyed on the root
// and holds until it is withdrawn; beside it is the digest of each kind and
// each path as the person accepted them, which is what lets a session say
// what moved and hold it until they accept that too.
// The answer lives here rather than in the checkout because a file in a
// checkout is the thing being decided about.
// See
// docs/capabilities/approvals-and-safety.md#a-checkout-declares-what-it-runs.

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// The bounds on what is kept of a checkout's covered files: a copy is a
// convenience for reading a change, and a checkout that puts a book in a
// skill must not grow the store by one. A file past a bound keeps its digest
// and no content, never a truncated one.
const (
	// trustFileMax is the most content kept for one file.
	trustFileMax = 256 << 10
	// trustCheckoutMax is the most content kept for one checkout.
	trustCheckoutMax = 2 << 20
)

// TrustedFile is one covered file as a trust answer accepted it. Path is
// slash-separated from the checkout root, Digest is the digest of the bytes
// accepted, and Content is those bytes, or nil where none were kept: a link,
// an unreadable file, one past a bound. An empty file is a non-nil empty slice.
type TrustedFile struct {
	Path    string
	Digest  string
	Content []byte
}

// ProjectTrusted returns the digest of each kind the checkout under root was
// last read at, if it was ever trusted. A row recorded before digests were
// kept per kind answers with none.
func (db *DB) ProjectTrusted(root string) (map[string]string, bool) {
	var kinds string
	// No row and a broken read are the same answer here, and it is the safe
	// one: a checkout nobody can show an answer for is a checkout that has
	// not been answered for.
	if err := db.sql.QueryRow(`SELECT kinds FROM project_trust WHERE root = ?`, root).Scan(&kinds); err != nil {
		return nil, false
	}
	var digests map[string]string
	// A column that will not parse is read as a row with no digests: the
	// answer is still on record, and it says nothing about what the files
	// said, so the checkout is held until the person answers again.
	if err := json.Unmarshal([]byte(kinds), &digests); err != nil {
		return nil, true
	}
	return digests, true
}

// TrustProject records that the checkout under root may load what it
// defines, with the digests it stands at, replacing an earlier answer. files
// are the covered files as accepted: they replace the earlier copy in the same
// transaction as the record, so a record and its copy cannot disagree, and
// the checkout's decline is forgotten, since it was an answer to what no
// longer stands.
func (db *DB) TrustProject(root, fingerprint string, kinds map[string]string, files []TrustedFile) error {
	enc, err := json.Marshal(kinds)
	if err != nil {
		return err
	}
	return db.inTrustTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO project_trust (root, fingerprint, kinds) VALUES (?, ?, ?)
			 ON CONFLICT(root) DO UPDATE SET fingerprint = excluded.fingerprint, kinds = excluded.kinds,
			 trusted_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
			root, fingerprint, string(enc)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM project_trust_declined WHERE root = ?`, root); err != nil {
			return err
		}
		return replaceTrustedFiles(tx, root, fingerprint, files)
	})
}

// RestampProject moves an existing answer to the digests the checkout stands
// at now, where what moved is not news: digests the record was kept without.
// files replace the copy whole, in the same transaction. It never creates an
// answer — a checkout with no row is one nobody has trusted — and it leaves
// when the answer was given alone. It reports whether there was a row to move.
func (db *DB) RestampProject(root, fingerprint string, kinds map[string]string, files []TrustedFile) (bool, error) {
	return db.restamp(root, fingerprint, kinds, func(tx *sql.Tx, _ string) error {
		return replaceTrustedFiles(tx, root, fingerprint, files)
	})
}

// RestampProjectFile is RestampProject for the person's own write of one
// file: the record moves, and only that file's copy does, to the bytes whose
// digest the record now holds. The copy of every other file stays as it was
// accepted.
func (db *DB) RestampProjectFile(root, fingerprint string, kinds map[string]string, file TrustedFile) (bool, error) {
	return db.restamp(root, fingerprint, kinds, func(tx *sql.Tx, was string) error {
		// Rows still bound to the record as it stood follow it; a row bound to
		// anything else was kept for a record that has since moved without it
		// (a build that did not know the copy), and stays unbound.
		if _, err := tx.Exec(`UPDATE project_trust_files SET fingerprint = ? WHERE root = ? AND fingerprint = ?`,
			fingerprint, root, was); err != nil {
			return err
		}
		return insertTrustedFile(tx, root, fingerprint, file)
	})
}

// restamp moves the record and then runs keep with the fingerprint the record
// held before, in the same transaction.
func (db *DB) restamp(root, fingerprint string, kinds map[string]string, keep func(tx *sql.Tx, was string) error) (bool, error) {
	enc, err := json.Marshal(kinds)
	if err != nil {
		return false, err
	}
	var had bool
	err = db.inTrustTx(func(tx *sql.Tx) error {
		var was string
		if err := tx.QueryRow(`SELECT fingerprint FROM project_trust WHERE root = ?`, root).Scan(&was); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		had = true
		if _, err := tx.Exec(`UPDATE project_trust SET fingerprint = ?, kinds = ? WHERE root = ?`,
			fingerprint, string(enc), root); err != nil {
			return err
		}
		return keep(tx, was)
	})
	return had, err
}

// DistrustProject withdraws the answer, the copy kept with it and any decline
// of it. It reports whether there was an answer.
func (db *DB) DistrustProject(root string) (bool, error) {
	var had bool
	err := db.inTrustTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM project_trust WHERE root = ?`, root)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		had = n > 0
		if _, err := tx.Exec(`DELETE FROM project_trust_files WHERE root = ?`, root); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM project_trust_declined WHERE root = ?`, root)
		return err
	})
	return had, err
}

// TrustedFiles are the covered files of the checkout under root as the answer
// accepted them, by path. None is the answer for a checkout with no copy: one
// trusted before copies were kept, or one nobody trusted. A file counts only
// where its copy was written with the record as it stands: a build that did
// not know the copy can move the record, and what it left behind is a copy of
// an earlier answer. A missing file is "no before kept", never "added".
func (db *DB) TrustedFiles(root string) (map[string]TrustedFile, error) {
	rows, err := db.sql.Query(`SELECT f.path, f.digest, f.content, f.content IS NOT NULL
		FROM project_trust_files f JOIN project_trust t ON t.root = f.root AND t.fingerprint = f.fingerprint
		WHERE f.root = ?`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TrustedFile{}
	for rows.Next() {
		var f TrustedFile
		var kept bool
		if err := rows.Scan(&f.Path, &f.Digest, &f.Content, &kept); err != nil {
			return nil, err
		}
		// The driver reads an empty blob as nil, which is also what a NULL
		// reads as; an empty file is content and a link is not.
		if kept && f.Content == nil {
			f.Content = []byte{}
		}
		out[f.Path] = f
	}
	return out, rows.Err()
}

// DeclinedTrust is the fingerprint the person chose to carry on without for
// the checkout under root, if they did. A broken read is no decline, which is
// the answer that shows them the change again.
func (db *DB) DeclinedTrust(root string) (fingerprint string, ok bool) {
	if err := db.sql.QueryRow(`SELECT fingerprint FROM project_trust_declined WHERE root = ?`, root).Scan(&fingerprint); err != nil {
		return "", false
	}
	return fingerprint, true
}

// DeclineTrust remembers that the person chose to carry on without what the
// checkout stands at, replacing an earlier decline. It is not an answer to
// trust: nothing loads because of it.
func (db *DB) DeclineTrust(root, fingerprint string) error {
	return db.execRetry(
		`INSERT INTO project_trust_declined (root, fingerprint) VALUES (?, ?)
		 ON CONFLICT(root) DO UPDATE SET fingerprint = excluded.fingerprint,
		 declined_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`, root, fingerprint)
}

// inTrustTx runs fn in one transaction, tried again when SQLite refuses a lock.
func (db *DB) inTrustTx(fn func(*sql.Tx) error) error {
	return retryBusy(func() error {
		tx, err := db.sql.Begin()
		if err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Commit()
	})
}

func replaceTrustedFiles(tx *sql.Tx, root, fingerprint string, files []TrustedFile) error {
	if _, err := tx.Exec(`DELETE FROM project_trust_files WHERE root = ?`, root); err != nil {
		return err
	}
	for _, f := range files {
		if err := insertTrustedFile(tx, root, fingerprint, f); err != nil {
			return err
		}
	}
	return nil
}

// insertTrustedFile writes one row. Content past the per-file bound, or that
// would take the checkout past its own, is dropped here too, so no caller can
// store what the bounds forbid.
func insertTrustedFile(tx *sql.Tx, root, fingerprint string, f TrustedFile) error {
	content := f.Content
	if len(content) > trustFileMax {
		content = nil
	}
	if content != nil {
		var held int
		if err := tx.QueryRow(`SELECT COALESCE(SUM(LENGTH(content)), 0) FROM project_trust_files WHERE root = ? AND path <> ?`,
			root, f.Path).Scan(&held); err != nil {
			return err
		}
		if held+len(content) > trustCheckoutMax {
			content = nil
		}
	}
	var arg any
	if content != nil {
		arg = content
	}
	_, err := tx.Exec(
		`INSERT INTO project_trust_files (root, path, fingerprint, digest, content) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(root, path) DO UPDATE SET fingerprint = excluded.fingerprint, digest = excluded.digest,
		 content = excluded.content`,
		root, f.Path, fingerprint, f.Digest, arg)
	return err
}
