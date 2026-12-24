//go:build unix

package external

import (
	"io"
	"net"
)

func accept(socket string) (io.ReadWriteCloser, error) {
	l, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	return l.Accept()
}
