package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	"httpoversip/gateway/domain"
)

func TestManagerEnforcesDownloadBudget(t *testing.T) {
	manager := NewManager(domain.Transport{DownloadTotalBitrateBPS: 10, DownloadSingleBitrateBPS: 6, DownloadMaxParallelPerDevice: 1, DownloadMaxSegmentParallel: 2})
	release, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", Segments: 1})
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	defer release()
	if _, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", Segments: 1}); err == nil {
		t.Fatalf("second acquire should fail for same device")
	}
}

func TestManagerSnapshotCarriesMappingID(t *testing.T) {
	manager := NewManager(domain.Transport{DownloadTotalBitrateBPS: 100, DownloadSingleBitrateBPS: 10, DownloadMaxParallelPerDevice: 4, DownloadMaxSegmentParallel: 4})
	release, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", MappingID: "map-1", Segments: 1, BitrateBPS: 5})
	if err != nil {
		t.Fatalf("acquire failed: %v", err)
	}
	defer release()
	snapshot := manager.Snapshot()
	if len(snapshot.DownloadReservations) != 1 {
		t.Fatalf("expected one reservation, got %d", len(snapshot.DownloadReservations))
	}
	if snapshot.DownloadReservations[0].MappingID != "map-1" {
		t.Fatalf("expected mapping id to round-trip, got %q", snapshot.DownloadReservations[0].MappingID)
	}
}

func TestManagerReserveTransferWindowEnforcesTransferAndDeviceLimits(t *testing.T) {
	manager := NewManager(domain.Transport{
		DownloadTotalBitrateBPS:        100,
		DownloadSingleBitrateBPS:       10,
		DownloadMaxParallelPerDevice:   4,
		DownloadMaxSegmentParallel:     4,
		DownloadPerTransferWindowBytes: 64,
		DownloadPerDeviceWindowBytes:   96,
	})

	releaseTransfer, err := manager.ReserveTransferWindow(context.Background(), WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t1", Bytes: 64})
	if err != nil {
		t.Fatalf("first reserve failed: %v", err)
	}
	defer releaseTransfer()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := manager.ReserveTransferWindow(ctx, WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t1", Bytes: 1}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("same transfer should block on per-transfer window, got %v", err)
	}

	releaseDevice, err := manager.ReserveTransferWindow(context.Background(), WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t2", Bytes: 32})
	if err != nil {
		t.Fatalf("second transfer reserve failed: %v", err)
	}
	defer releaseDevice()

	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel2()
	if _, err := manager.ReserveTransferWindow(ctx2, WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t3", Bytes: 1}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("device window should block additional reserve, got %v", err)
	}

	snapshot := manager.Snapshot()
	if got, want := snapshot.ActiveDownloadWindowBytes, int64(96); got != want {
		t.Fatalf("ActiveDownloadWindowBytes = %d, want %d", got, want)
	}
	if got, want := snapshot.ActiveDownloadDeviceWindowBytes, int64(96); got != want {
		t.Fatalf("ActiveDownloadDeviceWindowBytes = %d, want %d", got, want)
	}
	if got, want := snapshot.DownloadPerTransferWindowBytes, int64(64); got != want {
		t.Fatalf("DownloadPerTransferWindowBytes = %d, want %d", got, want)
	}
	if got, want := snapshot.DownloadPerDeviceWindowBytes, int64(96); got != want {
		t.Fatalf("DownloadPerDeviceWindowBytes = %d, want %d", got, want)
	}

	releaseDevice()
	releaseTransfer()
	if _, err := manager.ReserveTransferWindow(context.Background(), WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t3", Bytes: 32}); err != nil {
		t.Fatalf("reserve should recover after release: %v", err)
	}
}

func TestManagerShapeTransferHonorsContextCancellation(t *testing.T) {
	manager := NewManager(domain.Transport{DownloadRateShapeBPS: 8})
	if err := manager.ShapeTransfer(context.Background(), CategoryDownload, 16); err != nil {
		t.Fatalf("first ShapeTransfer() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := manager.ShapeTransfer(ctx, CategoryDownload, 16); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second ShapeTransfer() error = %v, want deadline exceeded", err)
	}
}

func TestManagerReserveTransferWindowWakesWaiterAfterRelease(t *testing.T) {
	manager := NewManager(domain.Transport{
		DownloadTotalBitrateBPS:        100,
		DownloadSingleBitrateBPS:       10,
		DownloadMaxParallelPerDevice:   4,
		DownloadMaxSegmentParallel:     4,
		DownloadPerTransferWindowBytes: 64,
		DownloadPerDeviceWindowBytes:   64,
	})

	release, err := manager.ReserveTransferWindow(context.Background(), WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t1", Bytes: 64})
	if err != nil {
		t.Fatalf("initial reserve failed: %v", err)
	}
	defer release()

	acquired := make(chan struct{})
	go func() {
		release2, err := manager.ReserveTransferWindow(context.Background(), WindowSpec{Category: CategoryDownload, DeviceID: "d1", TransferID: "t1", Bytes: 32})
		if err == nil {
			release2()
			close(acquired)
		}
	}()

	time.Sleep(10 * time.Millisecond)
	release()

	select {
	case <-acquired:
	case <-time.After(120 * time.Millisecond):
		t.Fatalf("waiter did not wake after release")
	}
}

func TestManagerAcquireReleaseRestoresDeviceParallelBudget(t *testing.T) {
	manager := NewManager(domain.Transport{DownloadTotalBitrateBPS: 100, DownloadSingleBitrateBPS: 10, DownloadMaxParallelPerDevice: 1, DownloadMaxSegmentParallel: 2})
	release, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", Segments: 1, BitrateBPS: 10})
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	if _, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", Segments: 1, BitrateBPS: 10}); err == nil {
		t.Fatalf("second acquire should fail while first reservation is active")
	}
	release()
	if _, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", Segments: 1, BitrateBPS: 10}); err != nil {
		t.Fatalf("acquire after release should succeed, got %v", err)
	}
}

func TestManagerAcquireReleaseRestoresBitrateBudget(t *testing.T) {
	manager := NewManager(domain.Transport{DownloadTotalBitrateBPS: 10, DownloadSingleBitrateBPS: 6, DownloadMaxParallelPerDevice: 4, DownloadMaxSegmentParallel: 2})
	release, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d1", Segments: 1, BitrateBPS: 6})
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	if _, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d2", Segments: 1, BitrateBPS: 6}); err == nil {
		t.Fatalf("second acquire should fail while bitrate budget is exhausted")
	}
	release()
	if _, err := manager.Acquire(ReservationSpec{Category: CategoryDownload, DeviceID: "d2", Segments: 1, BitrateBPS: 6}); err != nil {
		t.Fatalf("acquire after bitrate release should succeed, got %v", err)
	}
}
