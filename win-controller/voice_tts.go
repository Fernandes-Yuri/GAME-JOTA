package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	edgeTrustedToken  = "6A5AA1D4EAFF4E9FB37E23D68491D6F4"
	edgeSecGECVersion = "2-143.0.3650.75"
	edgeUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0"
	defaultEdgeVoice  = "pt-BR-FranciscaNeural"
)

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeMaskedWSClientFrame(w io.Writer, opcode byte, payload []byte) error {
	header := []byte{0x80 | opcode}
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n < 65536:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(n))
		header = append(header, 0x80|127)
		header = append(header, buf[:]...)
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	header = append(header, mask[:]...)

	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(masked)
	return err
}

func readWSClientFrame(r *bufio.Reader) (byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	opcode := head[0] & 0x0F
	masked := (head[1] & 0x80) != 0
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > 2*1024*1024 {
		return 0, nil, fmt.Errorf("edge tts frame too large: %d", length)
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range data {
			data[i] ^= mask[i%4]
		}
	}
	return opcode, data, nil
}

func escapeSSML(text string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(text))
	return buf.String()
}

// SynthesizeEdgeTTS connects to Microsoft Edge ReadAloud TTS and returns MP3 bytes.
func SynthesizeEdgeTTS(text, voice string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("empty text")
	}
	if voice == "" {
		voice = defaultEdgeVoice
	}

	connID := randomHex(16)
	gec := generateSecMSGEC(time.Now())
	path := fmt.Sprintf(
		"/consumer/speech/synthesize/readaloud/edge/v1?TrustedClientToken=%s&Sec-MS-GEC=%s&Sec-MS-GEC-Version=%s&ConnectionId=%s",
		edgeTrustedToken, gec, edgeSecGECVersion, connID,
	)

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", "speech.platform.bing.com:443", &tls.Config{
		ServerName: "speech.platform.bing.com",
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return nil, fmt.Errorf("edge tts dial: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))

	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])
	muid := strings.ToUpper(randomHex(16))

	req := fmt.Sprintf(
		"GET %s HTTP/1.1\r\n"+
			"Host: speech.platform.bing.com\r\n"+
			"Upgrade: websocket\r\n"+
			"Connection: Upgrade\r\n"+
			"Sec-WebSocket-Key: %s\r\n"+
			"Sec-WebSocket-Version: 13\r\n"+
			"Origin: chrome-extension://jdiccldimpdaibmpdkjnbmckianbfold\r\n"+
			"User-Agent: %s\r\n"+
			"Cookie: muid=%s;\r\n"+
			"Pragma: no-cache\r\n"+
			"Cache-Control: no-cache\r\n\r\n",
		path, wsKey, edgeUserAgent, muid,
	)
	if _, err := conn.Write([]byte(req)); err != nil {
		return nil, fmt.Errorf("edge tts handshake write: %w", err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("edge tts handshake read: %w", err)
	}
	if !strings.Contains(statusLine, "101") {
		return nil, fmt.Errorf("edge tts handshake rejected: %s", strings.TrimSpace(statusLine))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	ts := time.Now().UTC().Format("Mon Jan 02 2006 15:04:05 GMT+0000 (Coordinated Universal Time)")
	configMsg := fmt.Sprintf(
		"X-Timestamp:%s\r\nContent-Type:application/json; charset=utf-8\r\nPath:speech.config\r\n\r\n"+
			`{"context":{"synthesis":{"audio":{"metadataoptions":{"sentenceBoundaryEnabled":"false","wordBoundaryEnabled":"false"},"outputFormat":"audio-24khz-48kbitrate-mono-mp3"}}}}`,
		ts,
	)
	if err := writeMaskedWSClientFrame(conn, 0x1, []byte(configMsg)); err != nil {
		return nil, fmt.Errorf("edge tts config: %w", err)
	}

	reqID := randomHex(16)
	ssml := fmt.Sprintf(
		"<speak version='1.0' xmlns='http://www.w3.org/2001/10/synthesis' xml:lang='pt-BR'>"+
			"<voice name='%s'><prosody pitch='+0Hz' rate='+5%%' volume='+0%%'>%s</prosody></voice></speak>",
		voice, escapeSSML(text),
	)
	ssmlMsg := fmt.Sprintf(
		"X-RequestId:%s\r\nContent-Type:application/ssml+xml\r\nX-Timestamp:%sZ\r\nPath:ssml\r\n\r\n%s",
		reqID, ts, ssml,
	)
	if err := writeMaskedWSClientFrame(conn, 0x1, []byte(ssmlMsg)); err != nil {
		return nil, fmt.Errorf("edge tts ssml: %w", err)
	}

	var audioBuf bytes.Buffer
	for {
		opcode, data, err := readWSClientFrame(br)
		if err != nil {
			if audioBuf.Len() > 0 {
				break
			}
			return nil, fmt.Errorf("edge tts read: %w", err)
		}
		switch opcode {
		case 0x8: // Close
			if audioBuf.Len() > 0 {
				return audioBuf.Bytes(), nil
			}
			return nil, fmt.Errorf("edge tts closed without audio")
		case 0x9: // Ping
			_ = writeMaskedWSClientFrame(conn, 0xA, data)
		case 0x1: // Text control message
			if strings.Contains(string(data), "Path:turn.end") {
				if audioBuf.Len() == 0 {
					return nil, fmt.Errorf("edge tts turn.end with 0 bytes")
				}
				return audioBuf.Bytes(), nil
			}
		case 0x2: // Binary audio chunk
			if len(data) < 2 {
				continue
			}
			hdrLen := int(binary.BigEndian.Uint16(data[:2]))
			if 2+hdrLen >= len(data) {
				continue
			}
			hdr := string(data[2 : 2+hdrLen])
			if strings.Contains(hdr, "Path:audio") {
				audioBuf.Write(data[2+hdrLen:])
			}
		}
	}
	if audioBuf.Len() == 0 {
		return nil, fmt.Errorf("edge tts produced empty audio")
	}
	return audioBuf.Bytes(), nil
}
