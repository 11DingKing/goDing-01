package store

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"arcticfreight/internal/domain/booking"
	"arcticfreight/internal/domain/handover"
	"arcticfreight/internal/domain/temperature"
	"arcticfreight/internal/domain/voyage"
)

// Store is the persistence layer. It keeps all aggregates in memory and
// optionally mirrors state to a JSON file. The embedded RWMutex serialises
// compound operations performed by the application service.
type Store struct {
	mu        sync.RWMutex
	voyages   map[string]*voyage.Voyage
	bookings  map[string]*booking.Booking
	tempLogs  map[string]*temperature.Log
	handovers map[string]*handover.Handover
	dataPath  string
}

// New creates a store. If dataPath is non-empty the store loads existing state
// and persists mutations to that file.
func New(dataPath string) *Store {
	s := &Store{
		voyages:   make(map[string]*voyage.Voyage),
		bookings:  make(map[string]*booking.Booking),
		tempLogs:  make(map[string]*temperature.Log),
		handovers: make(map[string]*handover.Handover),
		dataPath:  dataPath,
	}
	if dataPath != "" {
		s.load()
	}
	return s
}

// Lock, Unlock, RLock and RUnlock expose the mutex so the application service
// can perform atomic compound operations.
func (s *Store) Lock()    { s.mu.Lock() }
func (s *Store) Unlock()  { s.mu.Unlock() }
func (s *Store) RLock()   { s.mu.RLock() }
func (s *Store) RUnlock() { s.mu.RUnlock() }

// --- Voyages ---

func (s *Store) GetVoyage(id string) (*voyage.Voyage, bool) {
	v, ok := s.voyages[id]
	return v, ok
}

func (s *Store) SaveVoyage(v *voyage.Voyage) {
	s.voyages[v.ID] = v
}

func (s *Store) ListVoyages() []*voyage.Voyage {
	out := make([]*voyage.Voyage, 0, len(s.voyages))
	for _, v := range s.voyages {
		out = append(out, v)
	}
	return out
}

// --- Bookings ---

func (s *Store) GetBooking(id string) (*booking.Booking, bool) {
	b, ok := s.bookings[id]
	return b, ok
}

func (s *Store) SaveBooking(b *booking.Booking) {
	s.bookings[b.ID] = b
}

func (s *Store) ListBookings() []*booking.Booking {
	out := make([]*booking.Booking, 0, len(s.bookings))
	for _, b := range s.bookings {
		out = append(out, b)
	}
	return out
}

// --- Temperature logs ---

func (s *Store) GetTempLog(bookingID string) (*temperature.Log, bool) {
	l, ok := s.tempLogs[bookingID]
	return l, ok
}

func (s *Store) GetOrCreateTempLog(bookingID string) *temperature.Log {
	if l, ok := s.tempLogs[bookingID]; ok {
		return l
	}
	l := temperature.NewLog(bookingID)
	s.tempLogs[bookingID] = l
	return l
}

func (s *Store) ListTempLogs() []*temperature.Log {
	out := make([]*temperature.Log, 0, len(s.tempLogs))
	for _, l := range s.tempLogs {
		out = append(out, l)
	}
	return out
}

// --- Handovers ---

func (s *Store) GetHandover(bookingID string) (*handover.Handover, bool) {
	h, ok := s.handovers[bookingID]
	return h, ok
}

func (s *Store) SaveHandover(h *handover.Handover) {
	s.handovers[h.BookingID] = h
}

func (s *Store) ListHandovers() []*handover.Handover {
	out := make([]*handover.Handover, 0, len(s.handovers))
	for _, h := range s.handovers {
		out = append(out, h)
	}
	return out
}

// --- Persistence ---

type snapshot struct {
	Voyages   map[string]*voyage.Voyage     `json:"voyages"`
	Bookings  map[string]*booking.Booking   `json:"bookings"`
	TempLogs  map[string]*temperature.Log   `json:"temp_logs"`
	Handovers map[string]*handover.Handover `json:"handovers"`
}

// Save serialises the entire state to the data file. Must be called under the
// write lock. It returns nil only once a complete snapshot has been flushed to
// disk and atomically swapped into place, so a nil result means the data is
// durable; any write, flush, sync or close failure is surfaced to the caller.
func (s *Store) Save() error {
	return s.persist()
}

// persist streams the snapshot into a temporary file, flushes and syncs it, and
// only then renames it into place so that readers never observe a half-written
// state file. The flush, sync and close happen before the rename: deferring
// them would let the rename land while data still sits in the bufio buffer,
// leaving the file empty or truncated even though the function returned nil.
func (s *Store) persist() error {
	if s.dataPath == "" {
		return nil
	}
	snap := snapshot{
		Voyages:   s.voyages,
		Bookings:  s.bookings,
		TempLogs:  s.tempLogs,
		Handovers: s.handovers,
	}
	if dir := filepath.Dir(s.dataPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmpPath := s.dataPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	// Encode into the bufio writer, push every byte through to the file, and
	// fsync before closing. Each step is checked; on any failure the temp file
	// is removed so a later Save starts clean.
	writeErr := func() error {
		w := bufio.NewWriter(f)
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(snap); err != nil {
			return err
		}
		if err := w.Flush(); err != nil {
			return err
		}
		return f.Sync()
	}()
	closeErr := f.Close()
	if writeErr != nil {
		_ = os.Remove(tmpPath)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}
	return os.Rename(tmpPath, s.dataPath)
}

func (s *Store) load() {
	data, err := os.ReadFile(s.dataPath)
	if err != nil {
		return
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return
	}
	if snap.Voyages != nil {
		s.voyages = snap.Voyages
	}
	if snap.Bookings != nil {
		s.bookings = snap.Bookings
	}
	if snap.TempLogs != nil {
		s.tempLogs = snap.TempLogs
	}
	if snap.Handovers != nil {
		s.handovers = snap.Handovers
	}
}
