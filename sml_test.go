package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestGameAddressDefaultsTo7777(t *testing.T) {
	got, err := hostportWithDefault("203.0.113.10", gamePort)
	if err != nil || got != "203.0.113.10:7777" {
		t.Fatalf("%s %v", got, err)
	}
	got, err = hostportWithDefault("203.0.113.10:7778", gamePort)
	if err != nil || got != "203.0.113.10:7778" {
		t.Fatalf("%s %v", got, err)
	}
}

func TestHandshakeModListDropsFactoryGame(t *testing.T) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	errCh := make(chan error, 1)
	go func() {
		errCh <- serveFakeSML(pc)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mods, err := queryServerModList(ctx, pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[0].ModReference != "ContentLib" || mods[0].Version != "1.10.0" || mods[1].ModReference != "SML" || mods[1].Version != "3.12.1" {
		t.Fatalf("%+v", mods)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func serveFakeSML(pc *net.UDPConn) error {
	_ = pc.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 65535)
	n, client, err := pc.ReadFromUDP(buf)
	if err != nil {
		return err
	}
	hs, ok := parseHandshake(buf[:n])
	if !ok || hs.kind != hsInitial {
		return fmt.Errorf("expected initial handshake, ok=%v kind=%d", ok, hs.kind)
	}
	cookie := make([]byte, cookieBytes)
	binary.LittleEndian.PutUint16(cookie[0:2], 40)
	binary.LittleEndian.PutUint16(cookie[2:4], 7)
	if _, err := pc.WriteToUDP(challengePacket(cookie, 1.5), client); err != nil {
		return err
	}
	n, _, err = pc.ReadFromUDP(buf)
	if err != nil {
		return err
	}
	hs, ok = parseHandshake(buf[:n])
	if !ok || hs.kind != hsResponse {
		return fmt.Errorf("expected cookie response, ok=%v kind=%d", ok, hs.kind)
	}
	if _, err := pc.WriteToUDP(ackPacket(cookie), client); err != nil {
		return err
	}
	n, client, err = pc.ReadFromUDP(buf)
	if err != nil {
		return err
	}
	msgs, _, ok := parseData(buf[:n])
	if !ok || !hasKind(msgs, nmtHello) {
		return fmt.Errorf("expected NMT_Hello, ok=%v msgs=%v", ok, msgs)
	}
	seq := sendSeq{packet: 40}
	hello := encodeData(&seq, 7, true, controlMessage{kind: nmtDebugText, text: smlHelloText})
	if _, err := pc.WriteToUDP(hello, client); err != nil {
		return err
	}
	n, client, err = pc.ReadFromUDP(buf)
	if err != nil {
		return err
	}
	msgs, _, ok = parseData(buf[:n])
	if !ok || !hasText(msgs, smlHelloText) {
		return fmt.Errorf("expected SML_HELLO back, ok=%v msgs=%v", ok, msgs)
	}
	body := `{"ModList":{"FactoryGame":"1.0.0","ContentLib":"1.10.0","SML":"3.12.1"}}`
	list := encodeData(&seq, 7, false, controlMessage{kind: nmtModMessage, modRef: smlModReference, modID: smlMessageID, modBody: body})
	_, err = pc.WriteToUDP(list, client)
	return err
}

func hasKind(msgs []controlMessage, kind int) bool {
	for _, msg := range msgs {
		if msg.kind == kind {
			return true
		}
	}
	return false
}

func hasText(msgs []controlMessage, text string) bool {
	for _, msg := range msgs {
		if msg.text == text {
			return true
		}
	}
	return false
}

func TestQueryNoServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	// Nothing is listening. The handshake must fail without pretending a list arrived.
	_, err := queryServerModList(ctx, "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "no handshake reply") {
		t.Fatal(err)
	}
}
