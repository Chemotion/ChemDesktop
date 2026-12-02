package db

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"path/filepath"
	"sync"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"

	_ "modernc.org/sqlite"
)

const (
	minFileID int64 = 1_000_000
	maxFileID int64 = 999_999_999_999

	downloadColumns = `file_id, file_name, original_file_name, file_path, file_sum_on_download,
		file_size, file_download_timestamp, is_edited, is_created, exp,
		origin, path, token, source_url, is_kept`
)

type DownloadModel struct {
	FileId                float64   `json:"FileId"`
	FileName              string    `json:"FileName"`
	OriginalFileName      string    `json:"OriginalFileName"`
	FilePath              string    `json:"FilePath"`
	FileSumOnDownload     string    `json:"FileSumOnDownload"`
	FileSize              string    `json:"FileSize"`
	FileDownloadTimeStamp time.Time `json:"FileDownloadTimeStamp"`
	IsEdited              bool      `json:"IsEdited"`
	IsCreated             bool      `json:"IsCreated"`
	Exp                   int64     `json:"Exp"`
	Origin                string    `json:"Origin"`
	Path                  string    `json:"Path"`
	Token                 string    `json:"-"`
	SourceUrl             string    `json:"-"`
	IsKept                bool      `json:"IsKept"`
}

var (
	sqlDB  *sql.DB
	dbLock sync.Mutex
)

// NewFileID generates a uniformly random integer ID in [1_000_000, 999_999_999_999],
// losslessly representable in IEEE-754 float64, JS Number, and SQLite REAL.
func NewFileID() float64 {
	span := maxFileID - minFileID + 1
	n, err := rand.Int(rand.Reader, big.NewInt(span))
	if err == nil {
		return float64(minFileID + n.Int64())
	}

	// Clean fallback if crypto/rand is unavailable.
	fallback := time.Now().UnixNano() % span
	if fallback < 0 {
		fallback = -fallback
	}
	return float64(minFileID + fallback)
}

func ensureDBLocked() error {
	if sqlDB != nil {
		return nil
	}

	dbPath := filepath.Join(config.GetAppDataDir(), "downloads.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	// SQLite PRAGMAs (busy_timeout, synchronous) are connection-scoped; cap pool size to 1.
	db.SetMaxOpenConns(1)

	// Enable Write-Ahead Logging (WAL), normal synchronization, and a busy timeout
	_, _ = db.Exec("PRAGMA journal_mode=WAL;")
	_, _ = db.Exec("PRAGMA synchronous=NORMAL;")
	_, _ = db.Exec("PRAGMA busy_timeout=5000;")

	// Create table query
	query := `
	CREATE TABLE IF NOT EXISTS downloads (
		file_id REAL PRIMARY KEY,
		file_name TEXT,
		original_file_name TEXT,
		file_path TEXT,
		file_sum_on_download TEXT,
		file_size TEXT,
		file_download_timestamp TEXT,
		is_edited INTEGER,
		is_created INTEGER,
		exp INTEGER,
		origin TEXT,
		path TEXT,
		token TEXT,
		source_url TEXT,
		is_kept INTEGER
	);`

	if _, err := db.Exec(query); err != nil {
		_ = db.Close()
		return err
	}

	sqlDB = db
	return nil
}

// InitDB initializes the SQLite connection and runs table creations.
func InitDB() error {
	dbLock.Lock()
	defer dbLock.Unlock()
	return ensureDBLocked()
}

// CloseDB closes the active database connection.
func CloseDB() error {
	dbLock.Lock()
	defer dbLock.Unlock()

	if sqlDB != nil {
		err := sqlDB.Close()
		sqlDB = nil
		return err
	}
	return nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func scanDownloadRow(scanner interface{ Scan(...any) error }) (DownloadModel, error) {
	var d DownloadModel
	var ts string
	var isEdited, isCreated, isKept int

	err := scanner.Scan(
		&d.FileId, &d.FileName, &d.OriginalFileName, &d.FilePath, &d.FileSumOnDownload,
		&d.FileSize, &ts, &isEdited, &isCreated, &d.Exp,
		&d.Origin, &d.Path, &d.Token, &d.SourceUrl, &isKept,
	)
	if err != nil {
		return DownloadModel{}, err
	}

	d.IsEdited = isEdited != 0
	d.IsCreated = isCreated != 0
	d.IsKept = isKept != 0

	tVal, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		tVal, err = time.Parse(time.RFC3339, ts)
	}
	if err == nil {
		d.FileDownloadTimeStamp = tVal
	}

	return d, nil
}

// LoadDownloads reads and deserializes the list of downloads from the SQLite database.
func LoadDownloads() ([]DownloadModel, error) {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return nil, err
	}

	rows, err := sqlDB.Query(`
		SELECT ` + downloadColumns + `
		FROM downloads
		ORDER BY file_download_timestamp DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []DownloadModel
	for rows.Next() {
		d, err := scanDownloadRow(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, d)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return list, nil
}

// GetDownloadByID retrieves a single download record by its file ID.
func GetDownloadByID(fileID float64) (DownloadModel, bool, error) {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return DownloadModel{}, false, err
	}

	row := sqlDB.QueryRow(`SELECT `+downloadColumns+` FROM downloads WHERE file_id = ?`, fileID)
	d, err := scanDownloadRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return DownloadModel{}, false, nil
	}
	if err != nil {
		return DownloadModel{}, false, err
	}
	return d, true, nil
}

// UpdateEditStatus atomically updates the edited flag and file size for a download.
func UpdateEditStatus(fileID float64, isEdited bool, fileSize string) error {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return err
	}

	_, err := sqlDB.Exec(
		`UPDATE downloads SET is_edited = ?, file_size = ? WHERE file_id = ?`,
		boolToInt(isEdited), fileSize, fileID,
	)
	return err
}

// MarkKept atomically clears is_edited and marks the download as kept.
func MarkKept(fileID float64) error {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return err
	}

	_, err := sqlDB.Exec(
		`UPDATE downloads SET is_edited = 0, is_kept = 1 WHERE file_id = ?`,
		fileID,
	)
	return err
}

// DeleteDownload atomically fetches and deletes a download record by file ID.
func DeleteDownload(fileID float64) (DownloadModel, bool, error) {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return DownloadModel{}, false, err
	}

	tx, err := sqlDB.Begin()
	if err != nil {
		return DownloadModel{}, false, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	row := tx.QueryRow(`SELECT `+downloadColumns+` FROM downloads WHERE file_id = ?`, fileID)
	d, err := scanDownloadRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return DownloadModel{}, false, nil
	}
	if err != nil {
		return DownloadModel{}, false, err
	}

	if _, err := tx.Exec(`DELETE FROM downloads WHERE file_id = ?`, fileID); err != nil {
		return DownloadModel{}, false, err
	}

	if err := tx.Commit(); err != nil {
		return DownloadModel{}, false, err
	}
	return d, true, nil
}

// DeleteDownloadsByIDs deletes all downloads matching the given file IDs in a single transaction.
func DeleteDownloadsByIDs(fileIDs []float64) error {
	if len(fileIDs) == 0 {
		return nil
	}
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return err
	}

	tx, err := sqlDB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	stmt, err := tx.Prepare(`DELETE FROM downloads WHERE file_id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, id := range fileIDs {
		if _, err := stmt.Exec(id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// ClearDownloads removes all rows from the downloads table.
func ClearDownloads() error {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return err
	}

	_, err := sqlDB.Exec("DELETE FROM downloads")
	return err
}

// SaveDownloads serializes and writes the list of downloads atomically using transactions.
func SaveDownloads(list []DownloadModel) error {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return err
	}

	tx, err := sqlDB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.Exec("DELETE FROM downloads"); err != nil {
		return err
	}

	stmt, err := tx.Prepare(`
		INSERT INTO downloads (
			file_id, file_name, original_file_name, file_path, file_sum_on_download,
			file_size, file_download_timestamp, is_edited, is_created, exp,
			origin, path, token, source_url, is_kept
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, d := range list {
		_, err = stmt.Exec(
			d.FileId, d.FileName, d.OriginalFileName, d.FilePath, d.FileSumOnDownload,
			d.FileSize, d.FileDownloadTimeStamp.Format(time.RFC3339Nano),
			boolToInt(d.IsEdited), boolToInt(d.IsCreated), d.Exp,
			d.Origin, d.Path, d.Token, d.SourceUrl, boolToInt(d.IsKept),
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// AppendDownload appends a new download to the database.
func AppendDownload(item DownloadModel) error {
	dbLock.Lock()
	defer dbLock.Unlock()
	if err := ensureDBLocked(); err != nil {
		return err
	}

	_, err := sqlDB.Exec(`
		INSERT OR REPLACE INTO downloads (
			file_id, file_name, original_file_name, file_path, file_sum_on_download,
			file_size, file_download_timestamp, is_edited, is_created, exp,
			origin, path, token, source_url, is_kept
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.FileId, item.FileName, item.OriginalFileName, item.FilePath, item.FileSumOnDownload,
		item.FileSize, item.FileDownloadTimeStamp.Format(time.RFC3339Nano),
		boolToInt(item.IsEdited), boolToInt(item.IsCreated), item.Exp,
		item.Origin, item.Path, item.Token, item.SourceUrl, boolToInt(item.IsKept),
	)
	return err
}
