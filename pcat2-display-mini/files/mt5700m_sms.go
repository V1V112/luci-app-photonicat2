package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/warthog618/sms"
	"github.com/warthog618/sms/encoding/pdumode"
	"github.com/warthog618/sms/encoding/tpdu"
)

const mt5700mSMSListMarker = "===== SMS messages ====="

var lastMT5700MSMSAttempt time.Time

func getMT5700MSMS(limit int) string {
	// Theme changes can wake the renderer between polls. Keep modem reads
	// at the normal SMS cadence, including when the modem is busy.
	if time.Since(lastMT5700MSMSAttempt) < baseSmsInterval {
		return lastSuccessfulSmsJsonContent
	}
	lastMT5700MSMSAttempt = time.Now()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/mt5700m-read", "sms-list")
	cmd.WaitDelay = 2 * time.Second
	output, err := cmd.Output()
	if err != nil {
		log.Printf("MT5700M SMS list unavailable: %v", err)
		return lastSuccessfulSmsJsonContent
	}
	messages, err := parseMT5700MSMS(output, limit)
	if err != nil {
		log.Printf("MT5700M SMS list unavailable: %v", err)
		return lastSuccessfulSmsJsonContent
	}

	payload, err := json.Marshal(struct {
		Messages []SMS `json:"msg"`
	}{Messages: messages})
	if err != nil {
		return lastSuccessfulSmsJsonContent
	}
	lastSuccessfulSmsJsonContent = string(payload)
	return lastSuccessfulSmsJsonContent
}

func parseMT5700MSMS(output []byte, limit int) ([]SMS, error) {
	// The preceding storage query also emits an OK. Only an OK in the
	// CMGL section proves that the list read finished successfully.
	_, list, found := bytes.Cut(output, []byte(mt5700mSMSListMarker))
	if !found {
		return nil, errors.New("missing SMS list section")
	}
	collector := sms.NewCollector()
	defer collector.Close()
	messages := make([]SMS, 0)
	pendingPDU := false
	reader := bufio.NewScanner(bytes.NewReader(list))
	for reader.Scan() {
		line := strings.TrimSpace(reader.Text())
		switch {
		case line == "":
			continue
		case line == "OK" && !pendingPDU:
			sort.SliceStable(messages, func(i, j int) bool {
				return messages[i].Timestamp > messages[j].Timestamp
			})
			if limit > 0 && len(messages) > limit {
				messages = messages[:limit]
			}
			return messages, nil
		case strings.HasPrefix(line, "+CMGL:") && !pendingPDU:
			pendingPDU = true
		case pendingPDU:
			pdu, err := pdumode.UnmarshalHexString(line)
			if err != nil || len(pdu.TPDU) == 0 {
				return nil, errors.New("invalid SMS list record")
			}
			pendingPDU = false
			segment, err := sms.Unmarshal(pdu.TPDU, sms.AsMT)
			if err != nil || segment.SmsType() != tpdu.SmsDeliver {
				continue
			}
			parts, err := collector.Collect(*segment)
			if err != nil || len(parts) == 0 {
				continue
			}
			text, err := sms.Decode(parts)
			if err == nil {
				messages = append(messages, SMS{
					Sender:    parts[0].OA.Number(),
					Timestamp: parts[0].SCTS.Local().Format("2006-01-02 15:04:05"),
					Content:   string(text),
				})
			}
		}
	}
	return nil, errors.New("incomplete SMS list response")
}
