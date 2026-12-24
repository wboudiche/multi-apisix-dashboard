// Licensed to the Apache Software Foundation (ASF) under one or more
// contributor license agreements.  See the NOTICE file distributed with
// this work for additional information regarding copyright ownership.
// The ASF licenses this file to You under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with
// the License.  You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package services

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
)

// errNameEmpty says a DNS name exists and has no address: that of a headless
// Service with no pod.
var errNameEmpty = errors.New("the name has no address")

// lookupAddresses is the addresses of a name, or errNameEmpty.
func lookupAddresses(ctx context.Context, host string) ([]netip.Addr, error) {
	return lookupAddressesAt(ctx, host, "")
}

// lookupAddressesAt asks server, or the system's when it is "".
//
// Go gives one error for a name that does not exist and for one that has no
// address, which call for different repairs. Its own resolver is used, so that
// the answers can be read on their way to it: they tell the two apart.
func lookupAddressesAt(ctx context.Context, host, server string) ([]netip.Addr, error) {
	var exists atomic.Bool
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if server != "" {
				address = server
			}
			conn, err := new(net.Dialer).DialContext(ctx, network, address)
			if udp, ok := conn.(*net.UDPConn); ok && err == nil {
				return &answerReader{UDPConn: udp, exists: &exists}, nil
			}
			// An answer too long for UDP has addresses: nothing to read in it.
			return conn, err
		},
	}
	addresses, err := resolver.LookupNetIP(ctx, "ip", host)
	var notFound *net.DNSError
	if errors.As(err, &notFound) && notFound.IsNotFound && exists.Load() {
		return nil, errNameEmpty
	}
	return addresses, err
}

// answerReader is a connection to a DNS server that notes when it says that a
// name exists. Still a *net.UDPConn's methods: the resolver tells a connection
// that carries datagrams by them.
type answerReader struct {
	*net.UDPConn
	exists *atomic.Bool
}

func (c *answerReader) Read(b []byte) (int, error) {
	n, err := c.UDPConn.Read(b)
	// RFC 1035 §4.1.1: the fourth byte ends with the response code, 0 for a
	// name that exists, with addresses or without.
	if err == nil && n >= 4 && b[3]&0x0f == 0 {
		c.exists.Store(true)
	}
	return n, err
}
