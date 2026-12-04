package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"strings"
	"time"
)

// Wire values taken from the engine and from SML, not invented names.
//
// Control message ids are DEFINE_CONTROL_CHANNEL_MESSAGE in DataChannel.h
// (Hello 0, Challenge 3, DebugText 17). SML adds its own message with
// DEFINE_CONTROL_CHANNEL_MESSAGE_THREEPARAM(ModMessage, 40, FString, int32, FString)
// and sends type ("SML", 1) whose body is {"ModList":{...}}.
// Source: NetworkHandler.cpp and SMLNetworkManager.cpp at 0170e5fe.
//
// The stateless cookie header is the layout commented in
// StatelessConnectHandlerComponent: magic, session id, client id, handshake
// bit, then version bytes and packet type. The magic bits are
// net.MagicHeader in the game's DefaultEngine.ini
// (0101101000101110, verified).
//
// DTLSHandlerComponent is the encryption component
// (PacketHandlerComponents EncryptionComponent). A public write-up of that
// component says it prefixes three bits (encrypted, dtls-handshake, stop).
// Zero means the rest of the datagram is still the plaintext game packet.
// NMT_Hello is sent before encryption when EncryptionToken is empty, which
// is when SML flushes SML_HELLO.

const (
	magicHeaderBits = "0101101000101110"

	maxPacketID   = 16384
	maxChSequence = 1024
	maxChannels   = 32767

	cookieBytes = 20
	fillerBytes = 28

	nmtHello      = 0
	nmtChallenge  = 3
	nmtFailure    = 6
	nmtDebugText  = 17
	nmtModMessage = 40

	hsInitial   = 0
	hsChallenge = 1
	hsResponse  = 2
	hsAck       = 3

	smlModReference = "SML"
	smlMessageID    = 1
	smlHelloText    = "SML_HELLO"
)

type controlMessage struct {
	kind      int
	text      string
	modRef    string
	modID     int
	modBody   string
	failure   string
	challenge string
}

func queryServerModList(ctx context.Context, address string) ([]manifestMod, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
	}
	udpAddr, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		return nil, fmt.Errorf("server address: %w", err)
	}
	conn, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		return nil, fmt.Errorf("udp %s: %w", address, err)
	}
	defer conn.Close()

	var sentCount uint8 = 1
	if _, err := conn.Write(initialHandshake(sentCount)); err != nil {
		return nil, err
	}
	sentCount++

	var (
		sawChallenge bool
		sentHello    bool
		sentReply    bool
		packets      int
		lastHex      string
		seqs         = sendSeq{}
	)
	inAck := 0
	for {
		pkt, err := readDatagram(ctx, conn)
		if err != nil {
			if sawChallenge {
				return nil, fmt.Errorf("handshake with %s started (cookie challenge received, %d later datagrams) but no SML ModList arrived: %w", address, packets, err)
			}
			return nil, fmt.Errorf("no handshake reply from %s: %w. The stateless connect packet was sent. NMT_Hello is sent only after the server's cookie, and no datagram came back", address, err)
		}
		packets++
		if len(pkt) > 0 {
			n := len(pkt)
			if n > 24 {
				n = 24
			}
			lastHex = hex.EncodeToString(pkt[:n])
		}
		hs, ok := parseHandshake(pkt)
		if ok && hs.kind == hsChallenge {
			sawChallenge = true
			seqs.packet = hs.clientSeq
			inAck = hs.serverSeq - 1
			if _, err := conn.Write(responseHandshake(sentCount, hs)); err != nil {
				return nil, err
			}
			sentCount++
			continue
		}
		if ok && hs.kind == hsAck {
			if !sentHello {
				if err := writeMessages(conn, &seqs, inAck, true, controlMessage{kind: nmtHello}); err != nil {
					return nil, err
				}
				sentHello = true
			}
			continue
		}
		msgs, ack, dataOK := parseData(pkt)
		if !dataOK {
			continue
		}
		if ack >= 0 {
			inAck = ack
		}
		if !sentHello {
			if err := writeMessages(conn, &seqs, inAck, true, controlMessage{kind: nmtHello}); err != nil {
				return nil, err
			}
			sentHello = true
		}
		for _, msg := range msgs {
			if msg.kind == nmtDebugText && msg.text == smlHelloText && !sentReply {
				if err := writeMessages(conn, &seqs, inAck, false,
					controlMessage{kind: nmtDebugText, text: smlHelloText},
					controlMessage{kind: nmtModMessage, modRef: smlModReference, modID: smlMessageID, modBody: `{"ModList":{}}`},
				); err != nil {
					return nil, err
				}
				sentReply = true
			}
			if msg.kind == nmtModMessage && msg.modRef == smlModReference && msg.modID == smlMessageID && msg.modBody != `{"ModList":{}}` && strings.Contains(msg.modBody, "ModList") {
				mods, err := parseManifest([]byte(msg.modBody))
				if err != nil {
					return nil, fmt.Errorf("server ModList: %w", err)
				}
				return mods, nil
			}
			if msg.kind == nmtFailure && msg.failure != "" {
				return nil, fmt.Errorf("server closed the handshake: %s", msg.failure)
			}
		}
		if packets > 32 {
			break
		}
	}
	return nil, fmt.Errorf("no SML ModList from %s after %d datagrams (last %s)", address, packets, lastHex)
}

func readDatagram(ctx context.Context, conn *net.UDPConn) ([]byte, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(8 * time.Second)
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

type handshake struct {
	kind      int
	secret    uint
	timestamp float64
	cookie    []byte
	serverSeq int
	clientSeq int
}

func writeHandshakeHeader(b *bitBuf, kind int, sentCount uint8) {
	for _, c := range magicHeaderBits {
		if c == '1' {
			b.writeBit(1)
		} else {
			b.writeBit(0)
		}
	}
	b.writeBits(0, 2) // session
	b.writeBits(0, 3) // client
	b.writeBit(1)     // handshake
	b.writeBit(0)     // not a restart
	b.writeBits(2, 8) // min version
	b.writeBits(2, 8) // cur version
	b.writeBits(uint64(kind), 8)
	b.writeBits(uint64(sentCount), 8)
	b.writeBits(0, 32) // network version
	b.writeBits(0, 16) // network features
}

func initialHandshake(sentCount uint8) []byte {
	var b bitBuf
	writeHandshakeHeader(&b, hsInitial, sentCount)
	b.writeBit(0) // secret pad
	b.writeBytes(make([]byte, fillerBytes))
	pad := make([]byte, 16)
	_, _ = rand.Read(pad)
	b.writeBytes(pad)
	b.writeBit(1)
	return b.bytes()
}

func responseHandshake(sentCount uint8, hs handshake) []byte {
	var b bitBuf
	writeHandshakeHeader(&b, hsResponse, sentCount)
	b.writeBits(uint64(hs.secret), 1)
	writeFloat64(&b, hs.timestamp)
	b.writeBytes(hs.cookie)
	pad := make([]byte, 16)
	_, _ = rand.Read(pad)
	b.writeBytes(pad)
	b.writeBit(1)
	return b.bytes()
}

func parseHandshake(p []byte) (handshake, bool) {
	r := newBitReader(p)
	for _, c := range magicHeaderBits {
		bit := r.readBit()
		want := uint(0)
		if c == '1' {
			want = 1
		}
		if bit != want {
			return handshake{}, false
		}
	}
	r.readBits(2)
	r.readBits(3)
	if r.readBit() != 1 {
		return handshake{}, false
	}
	r.readBit() // restart
	r.readBits(8)
	r.readBits(8)
	kind := int(r.readBits(8))
	r.readBits(8)
	r.readBits(32)
	r.readBits(16)
	if r.err {
		return handshake{}, false
	}
	hs := handshake{kind: kind, secret: r.readBit()}
	switch kind {
	case hsChallenge, hsResponse, hsAck:
		hs.timestamp = readFloat64(r)
		hs.cookie = r.readBytes(cookieBytes)
		if r.err || len(hs.cookie) != cookieBytes {
			return handshake{}, false
		}
		hs.serverSeq = int(binary.LittleEndian.Uint16(hs.cookie[0:2])) & (maxPacketID - 1)
		hs.clientSeq = int(binary.LittleEndian.Uint16(hs.cookie[2:4])) & (maxPacketID - 1)
		return hs, true
	case hsInitial:
		return hs, true
	default:
		return handshake{}, false
	}
}

func writeFloat64(b *bitBuf, v float64) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], math.Float64bits(v))
	b.writeBytes(buf[:])
}

func readFloat64(r *bitReader) float64 {
	return math.Float64frombits(binary.LittleEndian.Uint64(r.readBytes(8)))
}

func writeFString(b *bitBuf, s string) {
	b.writeBits(uint64(uint32(len(s))), 32)
	b.writeBytes([]byte(s))
}

func readFString(r *bitReader) string {
	n := int32(r.readBits(32))
	if n < 0 || n > 1<<20 || r.err {
		r.err = true
		return ""
	}
	return string(r.readBytes(int(n)))
}

func encodeMessage(msg controlMessage) []byte {
	var b bitBuf
	switch msg.kind {
	case nmtHello:
		b.writeBits(nmtHello, 8)
		b.writeBits(1, 8) // little endian
		b.writeBits(0, 32)
		writeFString(&b, "")
		b.writeBits(0, 16)
	case nmtDebugText:
		b.writeBits(nmtDebugText, 8)
		writeFString(&b, msg.text)
	case nmtModMessage:
		b.writeBits(nmtModMessage, 8)
		writeFString(&b, msg.modRef)
		b.writeBits(uint64(uint32(msg.modID)), 32)
		writeFString(&b, msg.modBody)
	default:
		return nil
	}
	return b.bytes()
}

func decodeMessages(payload []byte, nbits int) []controlMessage {
	r := newBitReader(payload)
	var out []controlMessage
	for r.bitsLeft() >= 8 && r.n < nbits && !r.err {
		kind := int(r.readBits(8))
		switch kind {
		case nmtHello:
			r.readBits(8)
			r.readBits(32)
			_ = readFString(r)
			r.readBits(16)
			out = append(out, controlMessage{kind: kind})
		case nmtChallenge:
			out = append(out, controlMessage{kind: kind, challenge: readFString(r)})
		case nmtFailure:
			out = append(out, controlMessage{kind: kind, failure: readFString(r)})
		case nmtDebugText:
			out = append(out, controlMessage{kind: kind, text: readFString(r)})
		case nmtModMessage:
			ref := readFString(r)
			id := int(int32(r.readBits(32)))
			body := readFString(r)
			out = append(out, controlMessage{kind: kind, modRef: ref, modID: id, modBody: body})
		default:
			return out
		}
	}
	return out
}

func writeBunch(b *bitBuf, open bool, seq int, payload []byte, payloadBits int) {
	if open {
		b.writeBit(1)
	} else {
		b.writeBit(0)
	}
	b.writeBit(0) // close
	b.writeBit(0) // replication paused
	b.writeBit(1) // reliable
	b.writeBit(0) // package map exports
	b.writeBit(0) // must-be-mapped guids
	b.writeBit(0) // partial
	b.writeBits(uint64(seq), ceilLog2(maxChSequence))
	b.writeBits(0, ceilLog2(maxChannels)) // channel 0
	writePacked(b, uint32(payloadBits))
	for i := 0; i < payloadBits; i++ {
		bit := uint(0)
		if i/8 < len(payload) && (payload[i/8]>>(uint(i)%8))&1 == 1 {
			bit = 1
		}
		b.writeBit(bit)
	}
}

func writePacked(b *bitBuf, v uint32) {
	for i := 0; i < 5; i++ {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		b.writeBits(uint64(c), 8)
		if v == 0 {
			return
		}
	}
}

func readPacked(r *bitReader) uint32 {
	var v uint32
	for i := 0; i < 5; i++ {
		c := byte(r.readBits(8))
		v |= uint32(c&0x7f) << (7 * uint(i))
		if c&0x80 == 0 {
			return v
		}
	}
	r.err = true
	return v
}

func ceilLog2(n int) int {
	bits := 0
	v := 1
	for v < n {
		v <<= 1
		bits++
	}
	return bits
}

type sendSeq struct {
	packet  int
	channel int
}

func challengePacket(cookie []byte, timestamp float64) []byte {
	var b bitBuf
	writeHandshakeHeader(&b, hsChallenge, 1)
	b.writeBit(1)
	writeFloat64(&b, timestamp)
	b.writeBytes(cookie)
	return b.bytes()
}

func ackPacket(cookie []byte) []byte {
	var b bitBuf
	writeHandshakeHeader(&b, hsAck, 1)
	b.writeBit(1)
	writeFloat64(&b, -1)
	b.writeBytes(cookie)
	return b.bytes()
}

func encodeData(seqs *sendSeq, ack int, openFirst bool, msgs ...controlMessage) []byte {
	var b bitBuf
	writeDataPrefix(&b, false)
	b.writeBits(0, 3) // DTLS: not encrypted, not a dtls handshake
	b.writeBits(uint64(seqs.packet), ceilLog2(maxPacketID))
	seqs.packet = (seqs.packet + 1) & (maxPacketID - 1)
	if ack < 0 {
		ack = 0
	}
	b.writeBits(uint64(ack), ceilLog2(maxPacketID))
	b.writeBits(0, 8) // no ack history words
	first := openFirst
	for _, msg := range msgs {
		seqs.channel++
		if seqs.channel&(maxChSequence-1) == 0 {
			seqs.channel = 1
		}
		payload := encodeMessage(msg)
		writeBunch(&b, first, seqs.channel, payload, len(payload)*8)
		first = false
	}
	return b.bytes()
}

func writeMessages(conn *net.UDPConn, seqs *sendSeq, ack int, openFirst bool, msgs ...controlMessage) error {
	_, err := conn.Write(encodeData(seqs, ack, openFirst, msgs...))
	return err
}

func writeDataPrefix(b *bitBuf, handshake bool) {
	for _, c := range magicHeaderBits {
		if c == '1' {
			b.writeBit(1)
		} else {
			b.writeBit(0)
		}
	}
	b.writeBits(0, 2)
	b.writeBits(0, 3)
	if handshake {
		b.writeBit(1)
	} else {
		b.writeBit(0)
	}
}

func parseData(p []byte) ([]controlMessage, int, bool) {
	r := newBitReader(p)
	for _, c := range magicHeaderBits {
		bit := r.readBit()
		want := uint(0)
		if c == '1' {
			want = 1
		}
		if bit != want {
			return nil, 0, false
		}
	}
	r.readBits(2)
	r.readBits(3)
	if r.readBit() != 0 || r.err {
		return nil, 0, false
	}
	r.readBits(3) // dtls prefix
	pktID := int(r.readBits(ceilLog2(maxPacketID)))
	_ = r.readBits(ceilLog2(maxPacketID))
	hist := int(r.readBits(8))
	for i := 0; i < hist && i < 8; i++ {
		r.readBits(32)
	}
	var msgs []controlMessage
	for r.bitsLeft() > 16 && !r.err {
		r.readBit() // open
		if r.readBit() == 1 {
			r.readBit() // dormant
		}
		r.readBit() // paused
		reliable := r.readBit() == 1
		r.readBit()
		r.readBit()
		partial := r.readBit() == 1
		if reliable {
			r.readBits(ceilLog2(maxChSequence))
		}
		if partial {
			r.readBit()
			r.readBit()
		}
		r.readBits(ceilLog2(maxChannels))
		nbits := int(readPacked(r))
		if r.err || nbits < 0 || nbits > r.bitsLeft() {
			break
		}
		payload := r.readBitsAsBytes(nbits)
		msgs = append(msgs, decodeMessages(payload, nbits)...)
	}
	return msgs, pktID, true
}

func (r *bitReader) readBitsAsBytes(nbits int) []byte {
	out := make([]byte, (nbits+7)/8)
	for i := 0; i < nbits; i++ {
		if r.readBit() == 1 {
			out[i/8] |= 1 << (uint(i) % 8)
		}
	}
	return out
}
