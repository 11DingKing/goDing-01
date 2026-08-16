package store_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arcticfreight/internal/domain/booking"
	"arcticfreight/internal/domain/handover"
	"arcticfreight/internal/domain/temperature"
	"arcticfreight/internal/domain/voyage"
	"arcticfreight/internal/store"
)

func sampleVoyage(t *testing.T, id string) *voyage.Voyage {
	t.Helper()
	v, err := voyage.New(id, "MV Arctic Star", "haijie", "Haijie Shipping",
		"Ningbo-Zhoushan", "Hamburg",
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("build voyage: %v", err)
	}
	return v
}

func writeSampleState(t *testing.T, st *store.Store) {
	t.Helper()
	v := sampleVoyage(t, "voyage-1")
	b, err := booking.New("booking-1", "req-1", v.ID, "shipper-1", "Ningbo Battery Co",
		booking.CargoPowerBattery, 2, time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), 120000)
	if err != nil {
		t.Fatalf("build booking: %v", err)
	}
	if err := v.ReserveReefer(2); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	ho := handover.New("handover-1", b.ID, "Hamburg", time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC))

	st.Lock()
	defer st.Unlock()
	st.SaveVoyage(v)
	st.SaveBooking(b)
	st.SaveHandover(ho)
	log := st.GetOrCreateTempLog(b.ID)
	if err := log.RecordReading(temperature.Reading{
		BookingID: b.ID, Segment: temperature.SegmentTransit,
		Timestamp: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), TempC: 12.5,
	}); err != nil {
		t.Fatalf("record reading: %v", err)
	}
	st.Save()
}

func TestSaveProducesReadableStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := store.New(path)
	writeSampleState(t, st)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("state file unreadable: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("state file is empty after Save")
	}
	var snap map[string]json.RawMessage
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatalf("state file is not valid JSON (%d bytes): %v", len(data), err)
	}
	for _, key := range []string{"voyages", "bookings", "temp_logs", "handovers"} {
		if _, ok := snap[key]; !ok {
			t.Fatalf("state file missing %q section", key)
		}
	}
	if !strings.Contains(string(data), "booking-1") {
		t.Fatal("state file does not contain the saved booking")
	}
}

func TestStateSurvivesReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	writeSampleState(t, store.New(path))

	reloaded := store.New(path)
	reloaded.RLock()
	defer reloaded.RUnlock()

	v, ok := reloaded.GetVoyage("voyage-1")
	if !ok {
		t.Fatal("voyage lost after reload")
	}
	if v.BookedReeferSlots != 2 {
		t.Fatalf("expected 2 booked slots after reload, got %d", v.BookedReeferSlots)
	}
	b, ok := reloaded.GetBooking("booking-1")
	if !ok {
		t.Fatal("booking lost after reload")
	}
	if b.Status != booking.StatusLocked || b.ContainerCount != 2 {
		t.Fatalf("booking corrupted after reload: %+v", b)
	}
	if _, ok := reloaded.GetHandover("booking-1"); !ok {
		t.Fatal("handover lost after reload")
	}
	log, ok := reloaded.GetTempLog("booking-1")
	if !ok {
		t.Fatal("temperature log lost after reload")
	}
	if len(log.Readings) != 1 || log.Readings[0].TempC != 12.5 {
		t.Fatalf("temperature readings lost after reload: %+v", log.Readings)
	}
}

func TestSaveOverwritesPreviousState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := store.New(path)
	writeSampleState(t, st)

	st.Lock()
	v2 := sampleVoyage(t, "voyage-2")
	st.SaveVoyage(v2)
	st.Save()
	st.Unlock()

	reloaded := store.New(path)
	reloaded.RLock()
	defer reloaded.RUnlock()
	if len(reloaded.ListVoyages()) != 2 {
		t.Fatalf("expected 2 voyages after reload, got %d", len(reloaded.ListVoyages()))
	}
	if _, ok := reloaded.GetVoyage("voyage-2"); !ok {
		t.Fatal("second voyage missing after reload")
	}
}

func TestSaveCreatesMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "deeper", "state.json")
	writeSampleState(t, store.New(path))

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("state file not created: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("state file created but empty")
	}
}

func TestSaveLeavesNoTemporaryFileBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	writeSampleState(t, store.New(path))

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestSaveIsNoOpWithoutDataPath(t *testing.T) {
	st := store.New("")
	st.Lock()
	st.SaveVoyage(sampleVoyage(t, "voyage-mem"))
	st.Save()
	st.Unlock()

	st.RLock()
	defer st.RUnlock()
	if _, ok := st.GetVoyage("voyage-mem"); !ok {
		t.Fatal("in-memory voyage lost")
	}
}
