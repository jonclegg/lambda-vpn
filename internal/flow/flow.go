// Package flow carries one TCP connection or UDP association per multiplexed stream.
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

	"github.com/hashicorp/yamux"
	"github.com/quic-go/quic-go"
)

var shared = netip.MustParsePrefix("100.64.0.0/10")

func Public(ip netip.Addr) bool {
	return ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip) && ip.As4()[0] != 0 && ip.As4()[0] < 240
}

type quicStream struct {
	*quic.Stream
	connection *quic.Conn
}

func (s quicStream) LocalAddr() net.Addr  { return s.connection.LocalAddr() }
func (s quicStream) RemoteAddr() net.Addr { return s.connection.RemoteAddr() }

type channel struct {
	net.Conn
	datagram bool
	activity func()
	writer   sync.Mutex
}

// Both yamux and QUIC use Close for a write half-close.
func (c *channel) CloseWrite() error {
	c.writer.Lock()
	defer c.writer.Unlock()
	return c.Conn.Close()
}
func (c *channel) Close() error {
	if stream, ok := c.Conn.(quicStream); ok {
		stream.CancelRead(0)
	}
	c.SetDeadline(time.Now())
	return c.CloseWrite()
}
func (c *channel) Read(b []byte) (int, error) {
	var n int
	var err error
	if c.datagram {
		var header [2]byte
		if _, err = io.ReadFull(c.Conn, header[:]); err != nil {
			return 0, err
		}
		size := int(binary.BigEndian.Uint16(header[:]))
		if size > len(b) {
			return 0, io.ErrShortBuffer
		}
		n, err = io.ReadFull(c.Conn, b[:size])
	} else {
		n, err = c.Conn.Read(b)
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
		if _, err := c.Conn.Write(binary.BigEndian.AppendUint16(nil, uint16(len(b)))); err != nil {
			return 0, err
		}
	}
	n, err := c.Conn.Write(b)
	if n > 0 {
		c.activity()
	}
	return n, err
}

func Dial(ctx context.Context, connection *quic.Conn, network, address string, activity func()) (net.Conn, error) {
	return dial(ctx, network, address, activity, func(ctx context.Context) (net.Conn, error) {
		stream, err := connection.OpenStreamSync(ctx)
		if err != nil {
			return nil, err
		}
		return quicStream{stream, connection}, nil
	})
}

func DialGoogle(ctx context.Context, streams *yamux.Session, network, address string, activity func()) (net.Conn, error) {
	return dial(ctx, network, address, activity, func(ctx context.Context) (net.Conn, error) {
		return openGoogle(ctx, streams)
	})
}

func openGoogle(ctx context.Context, streams *yamux.Session) (net.Conn, error) {
	// yamux has no context-aware Open. Release a late stream on cancellation.
	type result struct {
		stream net.Conn
		err    error
	}
	opened := make(chan result)
	go func() {
		stream, err := streams.Open()
		select {
		case opened <- result{stream, err}:
		case <-ctx.Done():
			if stream != nil {
				stream.Close()
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case outcome := <-opened:
		return outcome.stream, outcome.err
	}
}

func dial(ctx context.Context, network, address string, activity func(), open func(context.Context) (net.Conn, error)) (net.Conn, error) {
	target, err := netip.ParseAddrPort(address)
	if err != nil || !Public(target.Addr()) || target.Port() == 0 || network != "tcp" && network != "udp" {
		return nil, errors.New("unsupported destination")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stream, err := open(ctx)
	if err != nil {
		return nil, err
	}
	c := &channel{Conn: stream, datagram: network == "udp", activity: activity}
	deadline, _ := ctx.Deadline()
	stream.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { stream.SetDeadline(time.Now()) })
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
	if !stop() {
		err = ctx.Err()
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	stream.SetDeadline(time.Time{})
	return c, nil
}

func Serve(ctx context.Context, connection *quic.Conn) {
	serve(ctx, func(ctx context.Context) (net.Conn, error) {
		stream, err := connection.AcceptStream(ctx)
		if err != nil {
			return nil, err
		}
		return quicStream{stream, connection}, nil
	})
}

func ServeGoogle(ctx context.Context, streams *yamux.Session) {
	serve(ctx, func(ctx context.Context) (net.Conn, error) {
		return streams.AcceptStreamWithContext(ctx)
	})
}

func serve(ctx context.Context, accept func(context.Context) (net.Conn, error)) {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	dialer := net.Dialer{Timeout: 9 * time.Second}
	// Match the QUIC stream ceiling so a multiplexed session cannot open
	// unlimited upstream sockets on the exit.
	slots := make(chan struct{}, 1024)
	for {
		stream, err := accept(ctx)
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			workers.Go(func() {
				defer func() { <-slots }()
				forward(ctx, stream, dialer.DialContext)
			})
		default:
			stream.Close()
		}
	}
}

func forward(ctx context.Context, stream net.Conn, connect func(context.Context, string, string) (net.Conn, error)) {
	c := &channel{Conn: stream, activity: func() {}}
	defer c.Close()
	interrupt := context.AfterFunc(ctx, func() { c.Close() })
	defer interrupt()
	stream.SetDeadline(time.Now().Add(12 * time.Second))
	var header [7]byte
	if _, err := io.ReadFull(stream, header[:]); err != nil {
		return
	}
	target := netip.AddrPortFrom(netip.AddrFrom4([4]byte(header[1:5])), binary.BigEndian.Uint16(header[5:]))
	if !Public(target.Addr()) {
		return
	}
	if header[0] == 1 {
		// Only Cloud Run can open ICMP sockets. The last two bytes carry
		// the echo payload length instead of a port.
		if _, google := stream.(*yamux.Stream); google {
			forwardEcho(ctx, stream, target.Addr(), int(target.Port()), echo)
		}
		return
	}
	if target.Port() == 0 {
		return
	}
	network := "tcp4"
	if header[0] == 17 {
		network = "udp4"
		c.datagram = true
	} else if header[0] != 6 {
		return
	}
	upstream, err := connect(ctx, network, target.String())
	if err != nil {
		stream.Write([]byte{1})
		return
	}
	defer upstream.Close()
	if _, err = stream.Write([]byte{0}); err != nil {
		return
	}
	stream.SetDeadline(time.Time{})
	stop := context.AfterFunc(ctx, func() { upstream.Close() })
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := copyPayload(upstream, c, c.datagram)
		if tcp, ok := upstream.(*net.TCPConn); ok && err == nil {
			tcp.CloseWrite()
		} else {
			upstream.Close()
		}
	}()
	copyPayload(c, upstream, c.datagram)
	c.CloseWrite()
	if c.datagram {
		c.SetReadDeadline(time.Now())
	}
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
	}
}

// io.Copy skips zero-length reads, which are valid UDP datagrams.
func copyPayload(destination, source net.Conn, datagram bool) error {
	if !datagram {
		_, err := io.Copy(destination, source)
		return err
	}
	buffer := make([]byte, 65535)
	for {
		count, err := source.Read(buffer)
		if err != nil {
			return err
		}
		if written, err := destination.Write(buffer[:count]); err != nil {
			return err
		} else if written != count {
			return io.ErrShortWrite
		}
	}
}
