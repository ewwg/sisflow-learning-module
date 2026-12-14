package ai

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/url"
	"testing"
	"time"
)

func TestSOCKS5DialContextSendsHostnameToProxy(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	targetSeen := make(chan string, 1)
	serverErr := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverErr <- acceptErr
			return
		}
		defer conn.Close()
		var greeting [2]byte
		if _, e := io.ReadFull(conn, greeting[:]); e != nil {
			serverErr <- e
			return
		}
		methods := make([]byte, int(greeting[1]))
		if _, e := io.ReadFull(conn, methods); e != nil {
			serverErr <- e
			return
		}
		if _, e := conn.Write([]byte{5, 0}); e != nil {
			serverErr <- e
			return
		}
		var header [5]byte
		if _, e := io.ReadFull(conn, header[:]); e != nil {
			serverErr <- e
			return
		}
		if header[0] != 5 || header[1] != 1 || header[3] != 3 {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		host := make([]byte, int(header[4]))
		if _, e := io.ReadFull(conn, host); e != nil {
			serverErr <- e
			return
		}
		var port [2]byte
		if _, e := io.ReadFull(conn, port[:]); e != nil {
			serverErr <- e
			return
		}
		targetSeen <- string(host) + ":" + stringPort(binary.BigEndian.Uint16(port[:]))
		_, e := conn.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		serverErr <- e
	}()

	proxyURL, _ := url.Parse("socks5://" + listener.Addr().String())
	dialContext, err := newSOCKS5DialContext(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := dialContext(context.Background(), "tcp", "example.test:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if got := <-targetSeen; got != "example.test:443" {
		t.Fatalf("proxy received target %q, want example.test:443", got)
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}

func TestSOCKS5DialContextSupportsUsernamePassword(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverErr := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverErr <- acceptErr
			return
		}
		defer conn.Close()
		var greeting [2]byte
		if _, e := io.ReadFull(conn, greeting[:]); e != nil {
			serverErr <- e
			return
		}
		methods := make([]byte, int(greeting[1]))
		if _, e := io.ReadFull(conn, methods); e != nil {
			serverErr <- e
			return
		}
		if len(methods) != 2 || methods[1] != 2 {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		if _, e := conn.Write([]byte{5, 2}); e != nil {
			serverErr <- e
			return
		}
		var authHeader [2]byte
		if _, e := io.ReadFull(conn, authHeader[:]); e != nil {
			serverErr <- e
			return
		}
		user := make([]byte, int(authHeader[1]))
		if _, e := io.ReadFull(conn, user); e != nil {
			serverErr <- e
			return
		}
		var passLen [1]byte
		if _, e := io.ReadFull(conn, passLen[:]); e != nil {
			serverErr <- e
			return
		}
		pass := make([]byte, int(passLen[0]))
		if _, e := io.ReadFull(conn, pass); e != nil {
			serverErr <- e
			return
		}
		if string(user) != "user" || string(pass) != "secret" {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		if _, e := conn.Write([]byte{1, 0}); e != nil {
			serverErr <- e
			return
		}
		var request [4]byte
		if _, e := io.ReadFull(conn, request[:]); e != nil {
			serverErr <- e
			return
		}
		if request[1] != 1 {
			serverErr <- io.ErrUnexpectedEOF
			return
		}
		var ipv4AndPort [6]byte
		if _, e := io.ReadFull(conn, ipv4AndPort[:]); e != nil {
			serverErr <- e
			return
		}
		_, e := conn.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		serverErr <- e
	}()

	proxyURL, _ := url.Parse("socks5h://user:secret@" + listener.Addr().String())
	dialContext, err := newSOCKS5DialContext(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := dialContext(ctx, "tcp", "127.0.0.1:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}

func stringPort(port uint16) string {
	return fmt.Sprintf("%d", port)
}
