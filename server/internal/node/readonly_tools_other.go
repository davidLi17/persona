//go:build !windows

package node

import (
	"context"
	"net"
)

func (n *Node) refreshReadonlySocket(context.Context)                 {}
func (n *Node) restrictReadonlySocket(context.Context, net.Conn) bool { return false }
