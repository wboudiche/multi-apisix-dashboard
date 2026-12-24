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
	"slices"
	"strings"
	"testing"
)

// newDNSServer is a DNS server that gives a name a response code and IPv4
// addresses.
func newDNSServer(t *testing.T, answer func(name string) (rcode byte, addresses []netip.Addr)) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			// The header is 12 bytes, then come the name, as labels preceded
			// by their length, the type and the class (RFC 1035 §4.1).
			var labels []string
			end := 12
			for end < n && buf[end] != 0 {
				length := int(buf[end])
				labels = append(labels, string(buf[end+1:end+1+length]))
				end += 1 + length
			}
			end++
			isA := buf[end+1] == 1
			rcode, addresses := answer(strings.Join(labels, "."))
			if !isA {
				addresses = nil
			}
			reply := slices.Clone(buf[:end+4])
			reply[2], reply[3] = 0x81, 0x80|rcode
			copy(reply[4:12], []byte{0, 1, 0, byte(len(addresses)), 0, 0, 0, 0})
			for _, address := range addresses {
				// The name is the question's, at byte 12; A, IN, 60 s.
				reply = append(reply, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
				reply = append(reply, address.AsSlice()...)
			}
			conn.WriteTo(reply, from)
		}
	}()
	return conn.LocalAddr().String()
}

// TestLookupAddresses_TellsMissingFromEmpty — clusters spec §5.3, §7.3: a name
// that does not exist and one that has no address are two alerts, and Go gives
// them one error.
func TestLookupAddresses_TellsMissingFromEmpty(t *testing.T) {
	const ok, serverFailure, noSuchName = 0, 2, 3
	server := newDNSServer(t, func(name string) (byte, []netip.Addr) {
		switch name {
		case "dp.test":
			return ok, []netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2")}
		case "empty.test":
			return ok, nil
		case "broken.test":
			return serverFailure, nil
		}
		return noSuchName, nil
	})
	ctx := context.Background()

	got, err := lookupAddressesAt(ctx, "dp.test.", server)
	if err != nil || len(got) != 2 {
		t.Errorf("a name with two addresses: %v, %v", got, err)
	}
	if _, err := lookupAddressesAt(ctx, "empty.test.", server); !errors.Is(err, errNameEmpty) {
		t.Errorf("a name with no address: %v", err)
	}
	for _, name := range []string{"missing.test.", "broken.test."} {
		if _, err := lookupAddressesAt(ctx, name, server); err == nil || errors.Is(err, errNameEmpty) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The name is written like this in a form: no dot at its end. Only a name
	// that does exist may be said to be empty.
	if _, err := lookupAddressesAt(ctx, "missing.test", server); err == nil || errors.Is(err, errNameEmpty) {
		t.Errorf("a name with no dot at its end: %v", err)
	}
}
