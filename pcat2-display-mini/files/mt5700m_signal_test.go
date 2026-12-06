package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

func TestMT5700MNSASignalStability(t *testing.T) {
	t.Setenv("PCAT2_MODEM_SOURCE", "mt5700m")
	restoreDisplayValues(t)
	globalData.Store("MT5700MMode", "5G NSA")
	globalData.Store("ActiveEgress", "mobile")
	now := time.Unix(1700000000, 0)
	pmuCovSwap(t, &mt5700mSignalNow, func() time.Time { return now })
	pmuCovSwap(t, &pdCovExecOutput, func(_ string, _ ...string) ([]byte, error) {
		return []byte(fmt.Sprintf("sysmode=LTE\nrsrp=-85\nsampled_at=%d\n", now.Unix())), nil
	})
	var nrRSRP = -99
	var noNR, busy bool
	pmuCovSwap(t, &readMT5700MSecondaryCells, func() ([]byte, error) {
		if busy {
			return nil, errors.New("modem busy")
		}
		if noNR {
			return []byte("^MONSSC: NONE\r\nOK\r\n"), nil
		}
		return []byte(fmt.Sprintf("^MONSSC: NR,633988,1,%d,-20,-10,0\r\nOK\r\n", nrRSRP)), nil
	})
	check := func(source string, rsrp, bars int, held bool) {
		t.Helper()
		reading := currentMT5700MSignal()
		if reading == nil || reading.Source != source || reading.RSRP != rsrp || reading.bars != bars || reading.Held != held {
			t.Fatalf("signal = %+v, want %s %d dBm, %d bars, held=%t", reading, source, rsrp, bars, held)
		}
	}
	poll := func() {
		now = now.Add(mt5700mSignalInterval)
		collectMT5700MSignal()
	}
	poll()
	check("nr", -99, 3, false)
	nrRSRP = -101
	poll()
	check("nr", -101, 3, false)
	nrRSRP = -102
	poll()
	check("nr", -102, 2, false)
	nrRSRP = -98
	poll()
	check("nr", -98, 2, false)
	nrRSRP = -97
	poll()
	check("nr", -97, 3, false)

	busy = true
	poll()
	check("nr", -97, 3, true)
	verifyMT5700MSignalStatus(t, "nr", -97, true)
	poll()
	check("lte_anchor", -85, 4, false)
	verifyMT5700MSignalStatus(t, "lte_anchor", -85, false)

	busy, nrRSRP = false, -101
	poll()
	check("nr", -101, 2, false)
	noNR = true
	poll()
	check("lte_anchor", -85, 4, false)
	noNR = false
	poll()
	check("nr", -101, 2, false)
	globalData.Store("MT5700MMode", "4G")
	check("lte", -85, 4, false)
	globalData.Store("ActiveEgress", "wifi")
	verifyMT5700MSignalStatus(t, "", 0, false)
}

func verifyMT5700MSignalStatus(t *testing.T, source string, rsrp int, held bool) {
	t.Helper()
	app := fiber.New()
	app.Get("/status", getStatus)
	response, err := app.Test(httptest.NewRequest("GET", "/status", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var status struct {
		Signal *mt5700mSignalReading `json:"cellular_signal"`
	}
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if source == "" && status.Signal == nil {
		return
	}
	if status.Signal == nil || status.Signal.Source != source || status.Signal.RSRP != rsrp || status.Signal.Held != held {
		t.Fatalf("HTTP signal = %+v, want %q %d dBm, held=%t", status.Signal, source, rsrp, held)
	}
}
