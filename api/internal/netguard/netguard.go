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

// Package netguard reads internal addresses for the outbound requests the
// backend makes on a user's behalf: the upstream "Test connection"
// (handlers/upstream.go, #308) and the data plane node supervision
// (services/node_guard.go). Each keeps its own policy; what they share is how
// an address is read, so a disguise one of them sees through, the other does
// too.
package netguard

import "net"

// MustCIDR parses a CIDR known at compile time.
func MustCIDR(cidr string) *net.IPNet {
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		panic("netguard: bad CIDR " + cidr + ": " + err.Error())
	}
	return n
}

// The IPv6 forms that carry an IPv4 address inside them. NAT64, 6to4 and the
// two deprecated v4-in-v6 formats have fixed prefixes, so a policy can refuse
// them as ranges; ISATAP has none - its prefix is whichever /64 the tunnel was
// given - so the only way to see what it carries is to read it out.
//
// On a host with NAT64, 64:ff9b::a00:1 is 10.0.0.1, and the upstream guard
// read it as an ordinary public IPv6 address and dialed it (#308).
var (
	NAT64WellKnown = MustCIDR("64:ff9b::/96")    // RFC 6052
	NAT64LocalUse  = MustCIDR("64:ff9b:1::/48")  // RFC 8215
	SixToFour      = MustCIDR("2002::/16")       // RFC 3056
	IPv4Compatible = MustCIDR("::/96")           // RFC 4291, deprecated
	IPv4Translated = MustCIDR("::ffff:0:0:0/96") // RFC 2765, deprecated
)

// EmbeddedIPv4 returns the IPv4 address an IPv6 address carries, and nil for
// every other address - including an IPv4 one, which is what stops the check
// that calls this from recurring more than once.
func EmbeddedIPv4(ip net.IP) net.IP {
	if ip.To4() != nil {
		return nil // already IPv4, including the IPv4-mapped form
	}
	v6 := ip.To16()
	if v6 == nil {
		return nil
	}
	switch {
	// RFC 4291 excludes the unspecified and loopback addresses from the
	// IPv4-compatible format: they carry no address, and answering 0.0.0.1 for
	// ::1 would be an answer somebody could believe.
	case IPv4Compatible.Contains(v6):
		if ip.IsUnspecified() || ip.IsLoopback() {
			return nil
		}
		return net.IPv4(v6[12], v6[13], v6[14], v6[15])
	// RFC 6052 puts the address in the last four bytes of a /96 prefix. The
	// local-use prefix is a /48, whose layout depends on the prefix length the
	// network chose, so it is refused as a range rather than read.
	case NAT64WellKnown.Contains(v6), IPv4Translated.Contains(v6):
		return net.IPv4(v6[12], v6[13], v6[14], v6[15])
	// RFC 3056: 2002:V4ADDR::/48.
	case SixToFour.Contains(v6):
		return net.IPv4(v6[2], v6[3], v6[4], v6[5])
	// RFC 5214: an interface identifier of [0200|0000]:5efe:V4ADDR, under any
	// prefix at all - which is why this one has to be read rather than listed.
	case v6[10] == 0x5e && v6[11] == 0xfe && v6[9] == 0x00 &&
		(v6[8] == 0x00 || v6[8] == 0x02):
		return net.IPv4(v6[12], v6[13], v6[14], v6[15])
	}
	return nil
}
