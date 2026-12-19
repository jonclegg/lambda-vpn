// Package stack terminates the Mac's TCP and UDP flows on a virtual IP link.
package stack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const mtu = 1280

// Run takes ownership of device. Each read and write must carry one raw IP packet.
// dial must connect through the tunnel and preserve datagram boundaries for UDP.
func Run(ctx context.Context, device io.ReadWriteCloser, dial func(context.Context, string, string) (net.Conn, error)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	closeDevice := sync.OnceFunc(func() { device.Close() })
	defer closeDevice()
	link := channel.New(tcp.DefaultReceiveBufferSize/mtu+1, mtu, "")
	defer link.Close()
	network := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	defer network.Destroy()
	if err := network.CreateNIC(1, link); err != nil {
		return errors.New(err.String())
	}
	// The intercepted destinations aren't assigned to the link. Receive for all
	// addresses and send replies with the original destination as their source.
	if err := network.SetPromiscuousMode(1, true); err != nil {
		return errors.New(err.String())
	}
	if err := network.SetSpoofing(1, true); err != nil {
		return errors.New(err.String())
	}
	network.SetRouteTable([]tcpip.Route{
		{Destination: header.IPv4EmptySubnet, NIC: 1},
		{Destination: header.IPv6EmptySubnet, NIC: 1},
	})

	// Bound outstanding SYNs to the listen backlog used by gVisor.
	streams := tcp.NewForwarder(network, 0, 4096, func(request *tcp.ForwarderRequest) {
		remote, err := dial(ctx, "tcp", request.ID().Local.String())
		if err != nil {
			request.Complete(true)
			return
		}
		var queue waiter.Queue
		endpoint, failure := request.CreateEndpoint(&queue)
		request.Complete(failure != nil)
		if failure != nil {
			remote.Close()
			return
		}
		relay(ctx, gonet.NewTCPConn(&queue, endpoint), remote, false)
	})
	network.SetTransportProtocolHandler(tcp.ProtocolNumber, streams.HandlePacket)
	datagrams := udp.NewForwarder(network, func(request *udp.ForwarderRequest) bool {
		var queue waiter.Queue
		endpoint, failure := request.CreateEndpoint(&queue)
		if failure != nil {
			return false
		}
		address := request.ID().Local.String()
		go func() {
			local := gonet.NewUDPConn(&queue, endpoint)
			remote, err := dial(ctx, "udp", address)
			if err != nil {
				local.Close()
				return
			}
			relay(ctx, local, remote, true)
		}()
		return true
	})
	network.SetTransportProtocolHandler(udp.ProtocolNumber, datagrams.HandlePacket)

	// Close interrupts a blocked device read when the writer fails or the VPN stops.
	interrupt := context.AfterFunc(ctx, closeDevice)
	defer interrupt()
	var writer sync.WaitGroup
	writer.Go(func() { cancel(writePackets(ctx, device, link)) })
	cancel(readPackets(device, link))
	writer.Wait()
	return context.Cause(ctx)
}

func readPackets(device io.Reader, link *channel.Endpoint) error {
	data := make([]byte, mtu)
	for {
		count, err := device.Read(data)
		if err != nil {
			return fmt.Errorf("read tunnel packet: %w", err)
		}
		if count == 0 {
			continue
		}
		var protocol tcpip.NetworkProtocolNumber
		switch data[0] >> 4 {
		case 4:
			protocol = ipv4.ProtocolNumber
		case 6:
			protocol = ipv6.ProtocolNumber
		default:
			continue
		}
		packet := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(data[:count])})
		link.InjectInbound(protocol, packet)
		packet.DecRef()
	}
}

func writePackets(ctx context.Context, device io.Writer, link *channel.Endpoint) error {
	for {
		packet := link.ReadContext(ctx)
		if packet == nil {
			return nil
		}
		view := packet.ToView()
		packet.DecRef()
		count, err := device.Write(view.AsSlice())
		size := view.Size()
		view.Release()
		if err != nil {
			return fmt.Errorf("write tunnel packet: %w", err)
		}
		if count != size {
			return io.ErrShortWrite
		}
	}
}

func relay(ctx context.Context, local, remote net.Conn, datagrams bool) {
	closeBoth := sync.OnceFunc(func() { local.Close(); remote.Close() })
	defer closeBoth()
	stop := context.AfterFunc(ctx, closeBoth)
	defer stop()

	var idle *time.Timer
	if datagrams {
		idle = time.AfterFunc(time.Minute, closeBoth)
		defer idle.Stop()
	}
	transfer := func(destination, source net.Conn) {
		if datagrams {
			data := make([]byte, 65535)
			for {
				count, err := source.Read(data)
				if err != nil {
					break
				}
				idle.Reset(time.Minute)
				if sent, err := destination.Write(data[:count]); err != nil || sent != count {
					break
				}
			}
		} else if _, err := io.Copy(destination, source); err == nil {
			if stream, ok := destination.(interface{ CloseWrite() error }); ok && stream.CloseWrite() == nil {
				return
			}
		}
		closeBoth()
	}
	var transfers sync.WaitGroup
	transfers.Go(func() { transfer(remote, local) })
	transfer(local, remote)
	transfers.Wait()
}
