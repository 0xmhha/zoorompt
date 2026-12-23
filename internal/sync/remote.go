package sync

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	gosync "sync"

	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/jackc/pgx/v5"
)

// RemoteDB abstracts the cloud Postgres database for strictly append-only ID-based sync (D-07, N-04).
// All writes use ON CONFLICT DO NOTHING semantics — ZERO SQL UPDATE statements exist anywhere.
type RemoteDB interface {
	RLSInspector
	ListIDs(ctx context.Context, table string) (map[string]bool, error)
	InsertRow(ctx context.Context, table string, row map[string]any) error
	FetchMissingRows(ctx context.Context, table string, localIDs map[string]bool) ([]map[string]any, error)
}

// PGXRemoteDB is an alias for PGXClient implementing both RLSInspector and RemoteDB via pure-Go pgx/v5.
type PGXRemoteDB = PGXClient

// PGXClient implements RLSInspector and RemoteDB over PostgreSQL using pure-Go github.com/jackc/pgx/v5 (CGO_ENABLED=0).
type PGXClient struct {
	mu           gosync.Mutex
	conn         *pgx.Conn
	knownSecrets []secrets.Value
}

// NewPGXClient wraps an already-established *pgx.Conn.
func NewPGXClient(conn *pgx.Conn) *PGXClient {
	return &PGXClient{conn: conn}
}

// ConnectPGX dials PostgreSQL using a connection URI without ever leaking credentials in returned errors (N-08).
func ConnectPGX(ctx context.Context, connString string) (*PGXClient, error) {
	if strings.TrimSpace(connString) == "" {
		return nil, errors.New("cloud postgres connection string is empty")
	}
	known := []secrets.Value{secrets.NewValue([]byte(connString))}
	cfg, err := pgx.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("parse cloud postgres config: %s", redactPGError(err, known...))
	}
	if cfg.Password != "" {
		known = append(known, secrets.NewValue([]byte(cfg.Password)))
	}
	// SEC-04: enforce TLS on all non-loopback cloud Postgres connections (never downgrade to plaintext).
	if !isLoopbackHost(cfg.Host) && cfg.TLSConfig == nil {
		return nil, errors.New("connect cloud postgres: TLS (sslmode=require/verify-full) is required for non-loopback hosts")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect cloud postgres: %s", redactPGError(err, known...))
	}
	return &PGXClient{conn: conn, knownSecrets: known}, nil
}

// ConnectPGXFromSecrets retrieves secrets.CloudPostgresURL from the OS keychain and dials PostgreSQL (N-08).
func ConnectPGXFromSecrets(ctx context.Context, sec *secrets.Store) (*PGXClient, error) {
	if sec == nil {
		return nil, errors.New("secrets store is required")
	}
	val, err := sec.Get(ctx, secrets.CloudPostgresURL)
	if err != nil {
		return nil, fmt.Errorf("load %s from keychain: %w", secrets.CloudPostgresURL, err)
	}
	return ConnectPGX(ctx, val.RevealString())
}

var (
	reURIUserinfo    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s@]+)@`)
	reDSNPassword    = regexp.MustCompile(`(?i)\b(password|passwd|pwd)\s*=\s*('[^']*'|"[^"]*"|\S+)`)
	reBearerToken    = regexp.MustCompile(`(?i)\b(Bearer\s+)([^\s,;]+)`)
	reSigV4Cred      = regexp.MustCompile(`(?i)(Credential=)([^,\s]+)`)
	reSigV4Signature = regexp.MustCompile(`(?i)(Signature=)([0-9a-fA-F]+)`)
)

func redactSyncText(msg string, known ...secrets.Value) string {
	out := secrets.RedactText(msg, known)
	out = reURIUserinfo.ReplaceAllString(out, "${1}[REDACTED]@")
	out = reDSNPassword.ReplaceAllString(out, "${1}=[REDACTED]")
	out = reBearerToken.ReplaceAllString(out, "${1}[REDACTED]")
	out = reSigV4Cred.ReplaceAllString(out, "${1}[REDACTED]")
	out = reSigV4Signature.ReplaceAllString(out, "${1}[REDACTED]")
	return out
}

func redactPGError(err error, known ...secrets.Value) string {
	if err == nil {
		return ""
	}
	return redactSyncText(err.Error(), known...)
}

// Close closes the underlying PostgreSQL connection.
func (c *PGXClient) Close(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close(ctx)
	c.conn = nil
	return err
}

// InspectRLS queries pg_catalog.pg_class for relrowsecurity & relforcerowsecurity across all 39 SyncedTables
// and inspects pg_catalog.pg_roles for current_user's rolbypassrls / rolsuper flags (F-27, RT-12, M-06).
func (c *PGXClient) InspectRLS(ctx context.Context) (map[string]RLSStatus, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, true, errors.New("pgx connection is closed")
	}

	rows, err := c.conn.Query(ctx, `
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema()
		  AND c.relkind IN ('r', 'p')
		  AND c.relname = ANY($1)
	`, SyncedTables)
	if err != nil {
		return nil, true, fmt.Errorf("query pg_class RLS status: %s", redactPGError(err, c.knownSecrets...))
	}
	statuses := make(map[string]RLSStatus, len(SyncedTables))
	for rows.Next() {
		var st RLSStatus
		if err := rows.Scan(&st.TableName, &st.RowSecurity, &st.ForceRowSecurity); err != nil {
			rows.Close()
			return nil, true, fmt.Errorf("scan pg_class RLS row: %s", redactPGError(err, c.knownSecrets...))
		}
		statuses[st.TableName] = st
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, true, fmt.Errorf("iterate pg_class RLS rows: %s", redactPGError(err, c.knownSecrets...))
	}
	rows.Close()

	var roleBypassRLS bool
	err = c.conn.QueryRow(ctx, `
		SELECT COALESCE(rolbypassrls, false) OR COALESCE(rolsuper, false)
		FROM pg_catalog.pg_roles
		WHERE rolname = current_user
	`).Scan(&roleBypassRLS)
	if err != nil {
		return nil, true, fmt.Errorf("query pg_roles bypassrls for current_user: %s", redactPGError(err, c.knownSecrets...))
	}

	return statuses, roleBypassRLS, nil
}

// ListIDs returns the set of canonical primary-key IDs present on Postgres for an allow-listed synced table.
func (c *PGXClient) ListIDs(ctx context.Context, table string) (map[string]bool, error) {
	sp, err := getTableSpec(table)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, errors.New("pgx connection is closed")
	}

	pkCols := make([]string, len(sp.PK))
	for i, col := range sp.PK {
		pkCols[i] = pgx.Identifier{col}.Sanitize()
	}
	query := fmt.Sprintf("SELECT %s FROM %s", strings.Join(pkCols, ", "), pgx.Identifier{sp.Name}.Sanitize())

	rows, err := c.conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list remote IDs for %s: %s", sp.Name, redactPGError(err, c.knownSecrets...))
	}
	defer rows.Close()

	ids := make(map[string]bool)
	scanVals := make([]any, len(sp.PK))
	scanPtrs := make([]any, len(sp.PK))
	for i := range scanVals {
		scanPtrs[i] = &scanVals[i]
	}
	for rows.Next() {
		if err := rows.Scan(scanPtrs...); err != nil {
			return nil, fmt.Errorf("scan remote ID for %s: %w", sp.Name, err)
		}
		norm := make([]any, len(scanVals))
		for i, v := range scanVals {
			norm[i] = normalizeValue(v)
		}
		ids[EncodeRowKey(norm...)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate remote IDs for %s: %w", sp.Name, err)
	}
	return ids, nil
}

// InsertRow appends one row into an allow-listed Postgres synced table using ON CONFLICT DO NOTHING (zero UPDATEs, N-04).
func (c *PGXClient) InsertRow(ctx context.Context, table string, row map[string]any) error {
	sp, err := getTableSpec(table)
	if err != nil {
		return err
	}
	query, args, err := buildPGInsertSQL(sp, row)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return errors.New("pgx connection is closed")
	}
	if _, err := c.conn.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("insert remote row into %s: %s", sp.Name, redactPGError(err, c.knownSecrets...))
	}
	return nil
}

// buildPGInsertSQL constructs a parameterized, strictly append-only INSERT ... ON CONFLICT DO NOTHING statement.
func buildPGInsertSQL(sp *tableSpec, row map[string]any) (string, []any, error) {
	if len(row) == 0 {
		return "", nil, fmt.Errorf("empty row for table %q", sp.Name)
	}
	// Validate all provided columns exist in the table schema (blocks arbitrary column injection).
	for col := range row {
		if !sp.colSet[col] {
			return "", nil, fmt.Errorf("unknown column %q for synced table %q", col, sp.Name)
		}
	}
	// Preserve canonical schema column order for deterministic SQL.
	var cols []string
	var placeholders []string
	var args []any
	idx := 1
	for _, col := range sp.Columns {
		val, ok := row[col]
		if !ok {
			continue
		}
		cols = append(cols, pgx.Identifier{col}.Sanitize())
		placeholders = append(placeholders, fmt.Sprintf("$%d", idx))
		args = append(args, normalizeValue(val))
		idx++
	}
	if len(cols) == 0 {
		return "", nil, fmt.Errorf("no valid columns provided for table %q", sp.Name)
	}
	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s) ON CONFLICT DO NOTHING",
		pgx.Identifier{sp.Name}.Sanitize(),
		strings.Join(cols, ", "),
		strings.Join(placeholders, ", "),
	)
	return query, args, nil
}

// FetchMissingRows returns all remote rows for table whose canonical primary key is absent from localIDs.
func (c *PGXClient) FetchMissingRows(ctx context.Context, table string, localIDs map[string]bool) ([]map[string]any, error) {
	sp, err := getTableSpec(table)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil, errors.New("pgx connection is closed")
	}

	cols := make([]string, len(sp.Columns))
	for i, col := range sp.Columns {
		cols[i] = pgx.Identifier{col}.Sanitize()
	}
	orderCols := make([]string, len(sp.PK))
	for i, col := range sp.PK {
		orderCols[i] = pgx.Identifier{col}.Sanitize()
	}
	query := fmt.Sprintf(
		"SELECT %s FROM %s ORDER BY %s ASC",
		strings.Join(cols, ", "),
		pgx.Identifier{sp.Name}.Sanitize(),
		strings.Join(orderCols, ", "),
	)

	rows, err := c.conn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("fetch remote rows for %s: %s", sp.Name, redactPGError(err, c.knownSecrets...))
	}
	defer rows.Close()

	var missing []map[string]any
	scanVals := make([]any, len(sp.Columns))
	scanPtrs := make([]any, len(sp.Columns))
	for i := range scanVals {
		scanPtrs[i] = &scanVals[i]
	}

	for rows.Next() {
		if err := rows.Scan(scanPtrs...); err != nil {
			return nil, fmt.Errorf("scan remote row for %s: %w", sp.Name, err)
		}
		rowMap := make(map[string]any, len(sp.Columns))
		for i, col := range sp.Columns {
			rowMap[col] = normalizeValue(scanVals[i])
		}
		key, err := RowKey(sp.Name, rowMap)
		if err != nil {
			return nil, err
		}
		if localIDs != nil && localIDs[key] {
			continue
		}
		missing = append(missing, rowMap)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate remote rows for %s: %w", sp.Name, err)
	}
	return missing, nil
}

// MemoryRemoteDB is a thread-safe in-memory RemoteDB + RLSInspector for deterministic unit & convergence tests.
// By default all 39 SyncedTables have RowSecurity=true and roleBypassRLS=false.
type MemoryRemoteDB struct {
	mu            gosync.RWMutex
	rls           map[string]RLSStatus
	roleBypassRLS bool
	inspectErr    error
	rows          map[string]map[string]map[string]any // table -> canonical rowKey -> row
	insertCalls   int
}

// NewMemoryRemoteDB initializes a MemoryRemoteDB with RLS enabled on all 39 SyncedTables and roleBypassRLS=false.
func NewMemoryRemoteDB() *MemoryRemoteDB {
	rls := make(map[string]RLSStatus, len(SyncedTables))
	rows := make(map[string]map[string]map[string]any, len(SyncedTables))
	for _, tbl := range SyncedTables {
		rls[tbl] = RLSStatus{
			TableName:        tbl,
			RowSecurity:      true,
			ForceRowSecurity: true,
		}
		rows[tbl] = make(map[string]map[string]any)
	}
	return &MemoryRemoteDB{
		rls:  rls,
		rows: rows,
	}
}

// SetTableRLS configures the simulated pg_class RLS flags for table (for RT-12 tests).
func (m *MemoryRemoteDB) SetTableRLS(table string, rowSecurity, forceRowSecurity bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rls[table] = RLSStatus{
		TableName:        table,
		RowSecurity:      rowSecurity,
		ForceRowSecurity: forceRowSecurity,
	}
}

// DeleteTableRLS removes table from the simulated pg_class response (testing explicit 39-table membership check, M-06).
func (m *MemoryRemoteDB) DeleteTableRLS(table string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rls, table)
}

// SetRoleBypassRLS configures whether current_user simulates BYPASSRLS/SUPERUSER privilege (M-06).
func (m *MemoryRemoteDB) SetRoleBypassRLS(bypass bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roleBypassRLS = bypass
}

// SetInspectError configures InspectRLS to return a simulated connection/query error.
func (m *MemoryRemoteDB) SetInspectError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inspectErr = err
}

// InspectRLS returns a defensive copy of the simulated RLS status map and roleBypassRLS flag.
func (m *MemoryRemoteDB) InspectRLS(_ context.Context) (map[string]RLSStatus, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.inspectErr != nil {
		return nil, true, m.inspectErr
	}
	cp := make(map[string]RLSStatus, len(m.rls))
	for k, v := range m.rls {
		cp[k] = v
	}
	return cp, m.roleBypassRLS, nil
}

// ListIDs returns all canonical row keys stored in table.
func (m *MemoryRemoteDB) ListIDs(_ context.Context, table string) (map[string]bool, error) {
	if _, err := getTableSpec(table); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	tbl := m.rows[table]
	out := make(map[string]bool, len(tbl))
	for k := range tbl {
		out[k] = true
	}
	return out, nil
}

// InsertRow appends row into table with ON CONFLICT DO NOTHING semantics (strictly append-only, never overwrites).
func (m *MemoryRemoteDB) InsertRow(_ context.Context, table string, row map[string]any) error {
	sp, err := getTableSpec(table)
	if err != nil {
		return err
	}
	for col := range row {
		if !sp.colSet[col] {
			return fmt.Errorf("unknown column %q for synced table %q", col, sp.Name)
		}
	}
	key, err := RowKey(sp.Name, row)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.insertCalls++
	if m.rows[sp.Name] == nil {
		m.rows[sp.Name] = make(map[string]map[string]any)
	}
	if _, exists := m.rows[sp.Name][key]; exists {
		return nil // ON CONFLICT DO NOTHING
	}
	m.rows[sp.Name][key] = cloneRow(row)
	return nil
}

// FetchMissingRows returns deterministic sorted copies of rows in table whose canonical key is absent from localIDs.
func (m *MemoryRemoteDB) FetchMissingRows(_ context.Context, table string, localIDs map[string]bool) ([]map[string]any, error) {
	sp, err := getTableSpec(table)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	tbl := m.rows[sp.Name]
	keys := make([]string, 0, len(tbl))
	for k := range tbl {
		if localIDs != nil && localIDs[k] {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, cloneRow(tbl[k]))
	}
	return out, nil
}

// RowCount returns the number of rows currently stored in table.
func (m *MemoryRemoteDB) RowCount(table string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.rows[table])
}

// TotalRows returns the total row count across all tables in MemoryRemoteDB.
func (m *MemoryRemoteDB) TotalRows() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	total := 0
	for _, tbl := range m.rows {
		total += len(tbl)
	}
	return total
}

// InsertCalls returns the number of InsertRow calls executed against MemoryRemoteDB.
func (m *MemoryRemoteDB) InsertCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.insertCalls
}

// GetRows returns deterministic sorted copies of all rows stored in table (for test assertions).
func (m *MemoryRemoteDB) GetRows(table string) []map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tbl := m.rows[table]
	keys := make([]string, 0, len(tbl))
	for k := range tbl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, cloneRow(tbl[k]))
	}
	return out
}
