package main

import (
	"testing"
	"time"
)

func assertDataMutexAvailableDuringAuthorization(
	t *testing.T,
	started <-chan struct{},
	release chan struct{},
	done <-chan error,
) {
	t.Helper()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		t.Fatal("authorization callback did not start")
		return
	}

	lockAcquired := make(chan struct{})
	go func() {
		dataMutex.Lock()
		dataMutex.Unlock()
		close(lockAcquired)
	}()

	select {
	case <-lockAcquired:
		// The shared database mutex is available while authorization waits.
	case <-time.After(3 * time.Second):
		close(release)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		select {
		case <-lockAcquired:
		case <-time.After(3 * time.Second):
		}
		t.Fatal("dataMutex remained locked while OpenNDS authorization was waiting")
		return
	}

	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("claim returned an unexpected error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("claim did not finish after authorization was released")
	}
}

func TestFreeTrialAuthorizationDoesNotHoldDataMutex(t *testing.T) {
	isolateFreeTrialDatabase(t)

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- claimFreeTrialWithSession(trialTestHash('f'), func() error {
			close(started)
			<-release
			return nil
		})
	}()

	assertDataMutexAvailableDuringAuthorization(t, started, release, done)
}

func TestProviderPassAuthorizationDoesNotHoldDataMutex(t *testing.T) {
	isolateProviderPassDatabase(t)

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- claimProviderPassWithSession(
			providerPassTestHash('f'),
			"daily",
			time.Now(),
			func() error {
				close(started)
				<-release
				return nil
			},
		)
	}()

	assertDataMutexAvailableDuringAuthorization(t, started, release, done)
}
