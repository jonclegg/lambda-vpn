// Package flow carries one TCP connection or UDP association per QUIC stream.
package flow

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

var shared = netip.MustParsePrefix("100.64.0.0/10")

func Public(ip netip.Addr) bool {
	return ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip) && ip.As4()[0] != 0 && ip.As4()[0] < 240
}

type channel struct {
	*quic.Stream
	connection *quic.Conn
	datagram   bool
	activity   func()
	writer     sync.Mutex
}

func (c *channel) LocalAddr() net.Addr  { return c.connection.LocalAddr() }
func (c *channel) RemoteAddr() net.Addr { return c.connection.RemoteAddr() }
func (c *channel) CloseWrite() error {
	c.writer.Lock()
	defer c.writer.Unlock()
	return c.Stream.Close()
}
func (c *channel) Close() error {
	c.CancelRead(0)
	c.SetWriteDeadline(time.Now())
	return c.CloseWrite()
}
func (c *channel) Read(b []byte) (int, error) {
	var n int
	var err error
	if c.datagram {
		var header [2]byte
		if _, err = io.ReadFull(c.Stream, header[:]); err != nil {
			return 0, err
		}
		size := int(binary.BigEndian.Uint16(header[:]))
		if size > len(b) {
			return 0, io.ErrShortBuffer
		}
		n, err = io.ReadFull(c.Stream, b[:size])
	} else {
		n, err = c.Stream.Read(b)
	}
	if n > 0 {
		c.activity()
	}
	return n, err
}
func (c *channel) Write(b []byte) (int, error) {
	c.writer.Lock()
	defer c.writer.Unlock()
	if c.datagram {
		if len(b) > 65507 {
			return 0, io.ErrShortBuffer
		}
		if _, err := c.Stream.Write(binary.BigEndian.AppendUint16(nil, uint16(len(b)))); err != nil {
			return 0, err
		}
	}
	n, err := c.Stream.Write(b)
	if n > 0 {
		c.activity()
	}
	return n, err
}

func Dial(ctx context.Context, connection *quic.Conn, network, address string, activity func()) (net.Conn, error) {
	target, err := netip.ParseAddrPort(address)
	if err != nil || !Public(target.Addr()) || target.Port() == 0 || network != "tcp" && network != "udp" {
		return nil, errors.New("unsupported destination")
	}
	stream, err := connection.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	c := &channel{Stream: stream, connection: connection, datagram: network == "udp", activity: activity}
	stream.SetDeadline(time.Now().Add(12 * time.Second))
	stop := context.AfterFunc(ctx, func() { stream.CancelRead(1); stream.CancelWrite(1) })
	defer stop()
	header := []byte{6}
	if c.datagram {
		header[0] = 17
	}
	header = append(header, target.Addr().AsSlice()...)
	header = binary.BigEndian.AppendUint16(header, target.Port())
	if _, err = stream.Write(header); err == nil {
		_, err = io.ReadFull(stream, header[:1])
		if err == nil && header[0] != 0 {
			err = errors.New("exit rejected destination")
		}
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	stream.SetDeadline(time.Time{})
	return c, nil
}

func Serve(ctx context.Context, connection *quic.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	for {
		stream, err := connection.AcceptStream(ctx)
		if err != nil {
			return
		}
		workers.Go(func() { forward(ctx, stream) })
	}
}

func forward(ctx context.Context, stream *quic.Stream) {
	c := &channel{Stream: stream, activity: func() {}}
	defer c.Close()
	stream.SetDeadline(time.Now().Add(12 * time.Second))
	var header [7]byte
	if _, err := io.ReadFull(stream, header[:]); err != nil {
		return
	}
	target := netip.AddrPortFrom(netip.AddrFrom4([4]byte(header[1:5])), binary.BigEndian.Uint16(header[5:]))
	if !Public(target.Addr()) || target.Port() == 0 {
		return
	}
	network := "tcp4"
	if header[0] == 17 {
		network = "udp4"
		c.datagram = true
	} else if header[0] != 6 {
		return
	}
	upstream, err := (&net.Dialer{Timeout: 9 * time.Second}).DialContext(ctx, network, target.String())
	if err != nil {
		stream.Write([]byte{1})
		return
	}
	defer upstream.Close()
	if _, err = stream.Write([]byte{0}); err != nil {
		return
	}
	stream.SetDeadline(time.Time{})
	stop := context.AfterFunc(ctx, func() { upstream.Close(); stream.CancelRead(1); stream.CancelWrite(1) })
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := io.CopyBuffer(upstream, c, make([]byte, 65536))
		if tcp, ok := upstream.(*net.TCPConn); ok && err == nil {
			tcp.CloseWrite()
		} else {
			upstream.Close()
		}
	}()
	io.CopyBuffer(c, upstream, make([]byte, 65536))
	c.CloseWrite()
	if c.datagram {
		c.CancelRead(0)
	}
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
	}
}
