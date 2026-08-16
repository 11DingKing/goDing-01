package app_test

import (
	"path/filepath"
	"testing"
	"time"

	"arcticfreight/internal/app"
	"arcticfreight/internal/domain/booking"
	"arcticfreight/internal/domain/temperature"
	"arcticfreight/internal/store"
)

// TestServiceStateSurvivesRestart drives a normal booking flow against a
// file-backed store and then reopens that file the way a restarted process
// would, expecting every committed change to still be there.
func TestServiceStateSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "arcticfreight-state.json")
	svc := app.New(store.New(path))

	sailing := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	v, err := svc.CreateVoyage(app.CreateVoyageRequest{
		VesselName: "MV Restart", CarrierID: "haijie", CarrierName: "Haijie Shipping",
		OriginPort: "Ningbo-Zhoushan", DestinationPort: "Hamburg",
		SailingTime: sailing, ETA: sailing.Add(19 * 24 * time.Hour), ReeferSlots: 4,
	})
	if err != nil {
		t.Fatalf("create voyage: %v", err)
	}
	b, err := svc.LockBooking(app.LockBookingRequest{
		RequestID: "restart-1", VoyageID: v.ID, ShipperID: "s1", ShipperName: "Yiwu Storage Co",
		CargoType: booking.CargoEnergyStorageCabinet, ContainerCount: 2,
		PaymentTime: sailing.Add(-20 * 24 * time.Hour), DepositCents: 150000,
	})
	if err != nil {
		t.Fatalf("lock booking: %v", err)
	}
	if _, err := svc.ConfirmBooking(b.ID, "circuit-R1"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	ts := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	if _, _, err := svc.RecordTemperature(b.ID, temperature.SegmentLoading, ts, 14.0); err != nil {
		t.Fatalf("record temperature: %v", err)
	}

	restarted := app.New(store.New(path))

	v2, err := restarted.GetVoyage(v.ID)
	if err != nil {
		t.Fatalf("voyage lost after restart: %v", err)
	}
	if v2.BookedReeferSlots != 2 {
		t.Fatalf("expected 2 booked slots after restart, got %d", v2.BookedReeferSlots)
	}
	if v2.ReeferSlotsAvailable() != 2 {
		t.Fatalf("expected 2 available slots after restart, got %d", v2.ReeferSlotsAvailable())
	}
	b2, err := restarted.GetBooking(b.ID)
	if err != nil {
		t.Fatalf("booking lost after restart: %v", err)
	}
	if b2.Status != booking.StatusConfirmed {
		t.Fatalf("expected confirmed after restart, got %s", b2.Status)
	}
	if b2.PowerCircuitID != "circuit-R1" {
		t.Fatalf("expected power circuit preserved, got %q", b2.PowerCircuitID)
	}
	log, err := restarted.GetTemperatureLog(b.ID)
	if err != nil {
		t.Fatalf("temperature log lost after restart: %v", err)
	}
	if len(log.Readings) != 1 || log.Readings[0].TempC != 14.0 {
		t.Fatalf("temperature readings lost after restart: %+v", log.Readings)
	}
}

// TestServiceStateSurvivesRestartAfterDischarge covers the later part of the
// workflow, where a handover record has already been created.
func TestServiceStateSurvivesRestartAfterDischarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "arcticfreight-state.json")
	svc := app.New(store.New(path))

	sailing := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	v, err := svc.CreateVoyage(app.CreateVoyageRequest{
		VesselName: "MV Handover", CarrierID: "haijie", CarrierName: "Haijie Shipping",
		OriginPort: "Ningbo-Zhoushan", DestinationPort: "Hamburg",
		SailingTime: sailing, ETA: sailing.Add(19 * 24 * time.Hour), ReeferSlots: 4,
	})
	if err != nil {
		t.Fatalf("create voyage: %v", err)
	}
	b, err := svc.LockBooking(app.LockBookingRequest{
		RequestID: "restart-2", VoyageID: v.ID, ShipperID: "s2", ShipperName: "Ningbo Battery Co",
		CargoType: booking.CargoPowerBattery, ContainerCount: 1,
		PaymentTime: sailing.Add(-20 * 24 * time.Hour), DepositCents: 90000,
	})
	if err != nil {
		t.Fatalf("lock booking: %v", err)
	}
	if _, err := svc.ConfirmBooking(b.ID, "circuit-R2"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if err := svc.LoadCargo(b.ID); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := svc.StartTransit(b.ID); err != nil {
		t.Fatalf("transit: %v", err)
	}
	discharge := time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)
	if err := svc.DischargeCargo(b.ID, discharge); err != nil {
		t.Fatalf("discharge: %v", err)
	}

	restarted := app.New(store.New(path))
	b2, err := restarted.GetBooking(b.ID)
	if err != nil {
		t.Fatalf("booking lost after restart: %v", err)
	}
	if b2.Status != booking.StatusDischarged {
		t.Fatalf("expected discharged after restart, got %s", b2.Status)
	}
	if _, err := restarted.CompleteHandover(b.ID, discharge.Add(time.Hour)); err != nil {
		t.Fatalf("handover record lost after restart: %v", err)
	}
}
