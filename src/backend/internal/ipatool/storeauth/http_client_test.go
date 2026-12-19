package storeauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"sync"
	"testing"
)

func TestEmbeddedAppleRootCAMatchesPinnedHash(t *testing.T) {
	block, _ := pem.Decode(appleRootCAPEM)
	if block == nil {
		t.Fatal("embedded Apple root PEM does not decode")
	}

	sum := sha256.Sum256(block.Bytes)
	if got := hex.EncodeToString(sum[:]); got != appleRootDERHash {
		t.Fatalf("embedded Apple root DER SHA-256 = %s, want %s", got, appleRootDERHash)
	}
}

func TestSwappableTransportConcurrentInstallAndCloseIdle(t *testing.T) {
	client := NewHTTPClient(nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if err := installAppleRoot(context.Background(), client); err != nil {
					t.Errorf("installAppleRoot() error = %v", err)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				client.CloseIdleConnections()
			}
		}()
	}
	wg.Wait()
}
