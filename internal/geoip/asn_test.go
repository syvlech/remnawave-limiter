package geoip

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNopResolver_AlwaysReturnsMiss(t *testing.T) {
	r := NopResolver{}
	info, ok := r.Lookup("8.8.8.8")
	if ok {
		t.Errorf("NopResolver.Lookup returned ok=true, want false")
	}
	if info.Number != 0 {
		t.Errorf("NopResolver.Lookup returned Number=%d, want 0", info.Number)
	}
	if info.Org != "" {
		t.Errorf("NopResolver.Lookup returned Org=%q, want empty", info.Org)
	}
}

func TestNewDBResolver_FileNotFound(t *testing.T) {
	_, err := NewDBResolver("/nonexistent/path/GeoLite2-ASN.mmdb")
	if err == nil {
		t.Fatal("expected error for nonexistent path, got nil")
	}
}

func TestNewDBResolver_EmptyPath(t *testing.T) {
	_, err := NewDBResolver("")
	if err == nil {
		t.Fatal("expected error for empty path, got nil")
	}
}

func TestDBResolver_Reload_NonexistentFile_ReturnsError(t *testing.T) {
	d := &DBResolver{}
	if err := d.Reload("/nonexistent/path/foo.mmdb"); err == nil {
		t.Fatal("expected error on Reload with nonexistent path, got nil")
	}
}

func TestDBResolver_Reload_EmptyPath_ReturnsError(t *testing.T) {
	d := &DBResolver{}
	if err := d.Reload(""); err == nil {
		t.Fatal("expected error on Reload with empty path, got nil")
	}
}

func mmdbString(s string) []byte {
	if len(s) < 29 {
		return append([]byte{2<<5 | byte(len(s))}, s...)
	}
	return append([]byte{2<<5 | 29, byte(len(s) - 29)}, s...)
}

func mmdbUint(typ byte, v uint64) []byte {
	var payload []byte
	for v > 0 {
		payload = append([]byte{byte(v)}, payload...)
		v >>= 8
	}
	if typ > 7 {
		return append([]byte{byte(len(payload)), typ - 7}, payload...)
	}
	return append([]byte{typ<<5 | byte(len(payload))}, payload...)
}

func mmdbMap(pairs ...[]byte) []byte {
	out := []byte{7<<5 | byte(len(pairs)/2)}
	for _, p := range pairs {
		out = append(out, p...)
	}
	return out
}

type testDB struct {
	record      []byte
	formatMajor uint64
	ipVersion   uint64
	recordSize  uint64
	buildEpoch  uint64
}

func asnRecord(asn uint32, org string) []byte {
	return mmdbMap(
		mmdbString("autonomous_system_number"), mmdbUint(6, uint64(asn)),
		mmdbString("autonomous_system_organization"), mmdbString(org),
	)
}

func validTestDB(asn uint32, org string) testDB {
	return testDB{record: asnRecord(asn, org), formatMajor: 2, ipVersion: 4, recordSize: 24, buildEpoch: 1}
}

func (d testDB) write(t *testing.T, path string) {
	t.Helper()
	const nodeCount = 1
	ptr := nodeCount + 16
	tree := []byte{0, 0, byte(ptr), 0, 0, byte(ptr)}

	var db []byte
	db = append(db, tree...)
	db = append(db, make([]byte, 16)...)
	db = append(db, d.record...)
	db = append(db, "\xAB\xCD\xEFMaxMind.com"...)
	db = append(db, mmdbMap(
		mmdbString("binary_format_major_version"), mmdbUint(5, d.formatMajor),
		mmdbString("binary_format_minor_version"), mmdbUint(5, 0),
		mmdbString("build_epoch"), mmdbUint(9, d.buildEpoch),
		mmdbString("database_type"), mmdbString("Test-ASN"),
		mmdbString("description"), mmdbMap(),
		mmdbString("ip_version"), mmdbUint(5, d.ipVersion),
		mmdbString("languages"), []byte{0, 11 - 7},
		mmdbString("node_count"), mmdbUint(6, nodeCount),
		mmdbString("record_size"), mmdbUint(5, d.recordSize),
	)...)

	if err := os.WriteFile(path, db, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTestMMDB(t *testing.T, path string, asn uint32, org string) {
	t.Helper()
	validTestDB(asn, org).write(t, path)
}

func writeTestMMDBWithIPVersion(t *testing.T, path string, asn uint32, org string, ipVersion uint64) {
	t.Helper()
	db := validTestDB(asn, org)
	db.ipVersion = ipVersion
	db.write(t, path)
}

func TestDBResolver_LookupAndReload(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.mmdb")
	second := filepath.Join(dir, "second.mmdb")
	writeTestMMDB(t, first, 64500, "First Net")
	writeTestMMDB(t, second, 64501, "Second Net")

	d, err := NewDBResolver(first)
	if err != nil {
		t.Fatalf("NewDBResolver: %v", err)
	}
	defer d.Close()

	if info, ok := d.Lookup("203.0.113.7"); !ok || info.Number != 64500 || info.Org != "First Net" {
		t.Fatalf("Lookup до Reload = %+v, %v", info, ok)
	}
	if err := d.Reload(second); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if info, ok := d.Lookup("203.0.113.7"); !ok || info.Number != 64501 || info.Org != "Second Net" {
		t.Fatalf("Lookup после Reload = %+v, %v", info, ok)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, ok := d.Lookup("203.0.113.7"); ok {
		t.Error("после Close поиск не должен находить записи")
	}
}

func TestDBResolver_LookupAddressFormats(t *testing.T) {
	v4Path := filepath.Join(t.TempDir(), "asn-v4.mmdb")
	writeTestMMDB(t, v4Path, 64500, "IPv4 Test Net")
	v4, err := NewDBResolver(v4Path)
	if err != nil {
		t.Fatal(err)
	}
	defer v4.Close()

	v6Path := filepath.Join(t.TempDir(), "asn-v6.mmdb")
	writeTestMMDBWithIPVersion(t, v6Path, 64501, "IPv6 Test Net", 6)
	v6, err := NewDBResolver(v6Path)
	if err != nil {
		t.Fatal(err)
	}
	defer v6.Close()

	wantV4 := ASNInfo{Number: 64500, Org: "IPv4 Test Net"}
	wantV6 := ASNInfo{Number: 64501, Org: "IPv6 Test Net"}
	tests := []struct {
		name string
		db   *DBResolver
		ip   string
		want ASNInfo
	}{
		{"IPv4", v4, "203.0.113.7", wantV4},
		{"IPv4 with whitespace", v4, " 203.0.113.7\t", wantV4},
		{"IPv4-mapped IPv6", v4, "::ffff:203.0.113.7", wantV4},
		{"bare IPv6", v6, "2001:db8::1234", wantV6},
		{"bracketed IPv6", v6, "[2001:db8::1234]", wantV6},
		{"bracketed IPv6 with whitespace", v6, " \t[2001:db8::1234]\n", wantV6},
		{"missing closing bracket", v6, "[2001:db8::1234", ASNInfo{}},
		{"IPv6 with port", v6, "[2001:db8::1234]:443", ASNInfo{}},
		{"bracketed IPv4", v4, "[203.0.113.7]", ASNInfo{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantOK := tt.want.Number != 0
			if got, ok := tt.db.Lookup(tt.ip); got != tt.want || ok != wantOK {
				t.Errorf("Lookup(%q) = (%+v, %v), want (%+v, %v)", tt.ip, got, ok, tt.want, wantOK)
			}
		})
	}
}

func TestDBResolver_ReloadDuringLookups(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "a.mmdb"), filepath.Join(dir, "b.mmdb")}
	writeTestMMDB(t, paths[0], 64500, "A Net")
	writeTestMMDB(t, paths[1], 64501, "B Net")

	d, err := NewDBResolver(paths[0])
	if err != nil {
		t.Fatalf("NewDBResolver: %v", err)
	}
	defer d.Close()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	var misses atomic.Int64
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				info, ok := d.Lookup("198.51.100.1")
				if !ok || (info.Org != "A Net" && info.Org != "B Net") {
					misses.Add(1)
				}
			}
		}()
	}

	for i := range 200 {
		if err := d.Reload(paths[i%2]); err != nil {
			t.Errorf("Reload: %v", err)
			break
		}
	}
	close(stop)
	wg.Wait()

	if n := misses.Load(); n != 0 {
		t.Errorf("%d поисков вернули пустой или повреждённый результат во время Reload", n)
	}
}

func TestDBResolver_BuildTime_ReadsDatabaseMetadata(t *testing.T) {
	built := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "asn.mmdb")
	db := validTestDB(64500, "Test Net")
	db.buildEpoch = uint64(built.Unix())
	db.write(t, path)

	d, err := NewDBResolver(path)
	if err != nil {
		t.Fatalf("NewDBResolver: %v", err)
	}
	defer d.Close()

	if got := d.BuildTime(); !got.Equal(built) {
		t.Errorf("BuildTime = %v, ожидалась дата сборки базы %v", got, built)
	}

	newer := built.Add(48 * time.Hour)
	db.buildEpoch = uint64(newer.Unix())
	reloaded := filepath.Join(t.TempDir(), "asn-new.mmdb")
	db.write(t, reloaded)
	if err := d.Reload(reloaded); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got := d.BuildTime(); !got.Equal(newer) {
		t.Errorf("BuildTime после Reload = %v, ожидалась %v", got, newer)
	}
}

func TestDBResolver_Lookup_UnusableRecordIsMiss(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record []byte
	}{
		{"номер AS записан строкой", mmdbMap(
			mmdbString("autonomous_system_number"), mmdbString("AS64500"),
			mmdbString("autonomous_system_organization"), mmdbString("Test Net"),
		)},
		{"организация записана числом", mmdbMap(
			mmdbString("autonomous_system_number"), mmdbUint(6, 64500),
			mmdbString("autonomous_system_organization"), mmdbUint(6, 7),
		)},
		{"номер AS равен нулю", asnRecord(0, "Test Net")},
		{"номера AS нет", mmdbMap(
			mmdbString("autonomous_system_organization"), mmdbString("Test Net"),
		)},
		{"пустая запись", mmdbMap()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "asn.mmdb")
			db := validTestDB(0, "")
			db.record = tc.record
			db.write(t, path)

			d, err := NewDBResolver(path)
			if err != nil {
				t.Fatalf("NewDBResolver: %v", err)
			}
			defer d.Close()

			if info, ok := d.Lookup("203.0.113.7"); ok || info != (ASNInfo{}) {
				t.Errorf("Lookup = %+v, %v; непригодная запись должна считаться промахом", info, ok)
			}
		})
	}
}

func TestDBResolver_Lookup_UnknownRecordFieldsAreIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "asn.mmdb")
	db := validTestDB(0, "")
	db.record = mmdbMap(
		mmdbString("network"), mmdbString("203.0.113.0/24"),
		mmdbString("autonomous_system_number"), mmdbUint(6, 64500),
		mmdbString("extra"), mmdbMap(mmdbString("nested"), mmdbUint(6, 1)),
		mmdbString("autonomous_system_organization"), mmdbString("Test Net"),
	)
	db.write(t, path)

	d, err := NewDBResolver(path)
	if err != nil {
		t.Fatalf("NewDBResolver: %v", err)
	}
	defer d.Close()

	if info, ok := d.Lookup("203.0.113.7"); !ok || info.Number != 64500 || info.Org != "Test Net" {
		t.Errorf("Lookup = %+v, %v; лишние поля записи не должны мешать чтению", info, ok)
	}
}

func TestDBResolver_NilReceiverIsSafe(t *testing.T) {
	var d *DBResolver
	if _, ok := d.Lookup("203.0.113.7"); ok {
		t.Error("Lookup без базы не должен находить записи")
	}
	if err := d.Reload("/nonexistent/path/foo.mmdb"); err == nil {
		t.Error("Reload без базы должен вернуть ошибку")
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close без базы: %v", err)
	}
}
