package main

import (
	"strings"
	"testing"
)

func TestParseMT5700MSMS(t *testing.T) {
	// A single GSM-7 message and two UCS-2 segments, received out of order.
	const prefix = "===== SMS storage =====\r\n+CPMS: 3,50,3,50,3,50\r\nOK\r\n" + mt5700mSMSListMarker + "\r\n"
	const single = "+CMGL: 1,1,,15\r\n0000049121430000622150710000000141\r\n"
	const part1 = "+CMGL: 2,0,,22\r\n004004912143000862215081000000080500032A02014F60\r\n"
	const part2 = "+CMGL: 3,0,,22\r\n004004912143000862215081000000080500032A0202597D\r\n"
	messages, err := parseMT5700MSMS([]byte(prefix+single+part2+part1+"OK\r\n"), 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[0].Content != "你好" || messages[1].Content != "A" {
		t.Fatalf("unexpected message list: %+v", messages)
	}
	if messages[0].Sender != "+1234" || messages[0].Timestamp <= messages[1].Timestamp {
		t.Fatalf("unexpected sender or message order: %+v", messages)
	}
	limited, err := parseMT5700MSMS([]byte(prefix+single+part2+part1+"OK\r\n"), 1)
	if err != nil || len(limited) != 1 || limited[0].Content != "你好" {
		t.Fatalf("unexpected limited message list: %+v (%v)", limited, err)
	}

	empty, err := parseMT5700MSMS([]byte(prefix+"OK\r\n"), 5)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("expected successful empty list, got %+v (%v)", empty, err)
	}
	for _, failed := range []string{strings.TrimSuffix(prefix, mt5700mSMSListMarker+"\r\n"), prefix + single, prefix + "+CMS ERROR: 500\r\n", prefix + "+CMGL: 1,0,,15\r\nOK\r\n"} {
		if _, err := parseMT5700MSMS([]byte(failed), 5); err == nil {
			t.Fatal("accepted an incomplete or failed list")
		}
	}
}
