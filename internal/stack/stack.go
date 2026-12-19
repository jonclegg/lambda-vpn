// Package stack terminates the Mac's TCP and UDP flows on a virtual IP link.
package stack

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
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

type pingFunc func(context.Context, netip.Addr, []byte) error

// Run takes ownership of device. Each read and write must carry one raw IP packet.
// dial must connect through the tunnel and preserve datagram boundaries for UDP.
func Run(ctx context.Context, device io.ReadWriteCloser, dial func(context.Context, string, string) (net.Conn, error), ping pingFunc) error {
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
	cancel(readPackets(ctx, device, link, ping))
	writer.Wait()
	return context.Cause(ctx)
}

func readPackets(ctx context.Context, device io.Reader, link *channel.Endpoint, ping pingFunc) error {
	ctx, cancel := context.WithCancel(ctx)
	var probes sync.WaitGroup
	defer probes.Wait()
	defer cancel()
	// One socket per probe at the exit. Bound queued probes by the link's
	// packet capacity so an echo flood cannot block TCP and UDP.
	slots := make(chan struct{}, tcp.DefaultReceiveBufferSize/mtu+1)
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
			// gVisor can answer ICMP itself. Only a verified response from
			// the exit may generate an echo reply on the virtual link.
			if count >= 20 && data[9] == 1 {
				if ping != nil && validEcho(data[:count]) {
					select {
					case slots <- struct{}{}:
						packet := append([]byte(nil), data[:count]...)
						probes.Go(func() {
							defer func() { <-slots }()
							if ping(ctx, netip.AddrFrom4([4]byte(packet[16:20])), packet[26:]) == nil && ctx.Err() == nil {
								sendReply(link, packet)
							}
						})
					default:
					}
				}
				continue
			}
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

// Forward unfragmented IPv4 Echo Requests without IP options.
func validEcho(packet []byte) bool {
	return len(packet) >= 28 && packet[0] == 0x45 && int(binary.BigEndian.Uint16(packet[2:])) == len(packet) &&
		binary.BigEndian.Uint16(packet[6:])&0xbfff == 0 && packet[20] == 8 && packet[21] == 0 &&
		checksum.Checksum(packet[:20], 0) == 0xffff && checksum.Checksum(packet[20:], 0) == 0xffff
}

func sendReply(link *channel.Endpoint, packet []byte) {
	source := [4]byte(packet[12:16])
	copy(packet[12:16], packet[16:20])
	copy(packet[16:20], source[:])
	// The virtual reply starts a fresh IP hop. Its echo ID and sequence
	// identify the Mac socket, independently of the Linux socket's ID.
	packet[8] = 64
	packet[10], packet[11] = 0, 0
	binary.BigEndian.PutUint16(packet[10:], ^checksum.Checksum(packet[:20], 0))
	packet[20], packet[22], packet[23] = 0, 0, 0
	binary.BigEndian.PutUint16(packet[22:], ^checksum.Checksum(packet[20:], 0))
	response := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
	defer response.DecRef()
	var packets stack.PacketBufferList
	packets.PushBack(response)
	link.WritePackets(packets)
}
