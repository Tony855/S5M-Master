# S5M-Agent RouterOS IPv4 CIDR overlap self-test
# Target: RouterOS 7.25.3+
# Safe: this script performs calculations only; it does not change router configuration.

:local cidrOverlaps do={
    :local firstText [:tostr $1]
    :local secondText [:tostr $2]
    :local firstColon [:find $firstText ":"]
    :local secondColon [:find $secondText ":"]
    :if (([:typeof $firstColon] != "nothing") || ([:typeof $secondColon] != "nothing")) do={
        :return false
    }
    :local firstSlash [:find $firstText "/"]
    :local secondSlash [:find $secondText "/"]
    :if (([:typeof $firstSlash] = "nothing") || ([:typeof $secondSlash] = "nothing")) do={
        :return false
    }
    :local firstPrefix [:tonum [:pick $firstText ($firstSlash + 1) [:len $firstText]]]
    :local secondPrefix [:tonum [:pick $secondText ($secondSlash + 1) [:len $secondText]]]
    :if (($firstPrefix < 0) || ($firstPrefix > 32) || ($secondPrefix < 0) || ($secondPrefix > 32)) do={
        :return false
    }
    :local firstIP [:toip [:pick $firstText 0 $firstSlash]]
    :local secondIP [:toip [:pick $secondText 0 $secondSlash]]
    :if (([:typeof $firstIP] != "ip") || ([:typeof $secondIP] != "ip")) do={
        :return false
    }
    :local firstMask (255.255.255.255 << (32 - $firstPrefix))
    :local secondMask (255.255.255.255 << (32 - $secondPrefix))
    :local firstNetwork ($firstIP & $firstMask)
    :local secondNetwork ($secondIP & $secondMask)
    # Two canonical IPv4 CIDR ranges overlap iff either network address,
    # masked with the other range's mask, equals the other's network address.
    :return (((($firstNetwork & $secondMask) = $secondNetwork)) || ((($secondNetwork & $firstMask) = $firstNetwork)))
}

:if ([$cidrOverlaps "172.30.250.0/24" "172.30.0.0/16"] != true) do={
    :error "FAIL: /24 inside /16 must overlap"
}
:if ([$cidrOverlaps "172.30.250.0/24" "172.30.250.128/25"] != true) do={
    :error "FAIL: /25 inside /24 must overlap"
}
:if ([$cidrOverlaps "10.0.0.0/8" "10.1.0.0/16"] != true) do={
    :error "FAIL: /16 inside /8 must overlap"
}
:if ([$cidrOverlaps "172.30.0.0/16" "172.30.250.0/24"] != true) do={
    :error "FAIL: /16 containing /24 must overlap in reverse argument order"
}
:if ([$cidrOverlaps "192.168.1.0/24" "192.168.1.0/24"] != true) do={
    :error "FAIL: identical prefixes must overlap"
}
:if ([$cidrOverlaps "172.30.250.0/24" "172.30.251.0/24"] != false) do={
    :error "FAIL: adjacent /24 networks must not overlap"
}
:if ([$cidrOverlaps "10.0.0.0/8" "11.0.0.0/8"] != false) do={
    :error "FAIL: distinct /8 networks must not overlap"
}
:if ([$cidrOverlaps "192.168.1.0/24" "192.168.2.10/32"] != false) do={
    :error "FAIL: host outside /24 must not overlap"
}
:if ([$cidrOverlaps "192.168.1.0/24" "192.168.1.10/32"] != true) do={
    :error "FAIL: host inside /24 must overlap"
}
:if ([$cidrOverlaps "2001:db8::/32" "172.30.0.0/16"] != false) do={
    :error "FAIL: IPv6 input must be rejected by the IPv4 overlap helper"
}
:if ([$cidrOverlaps "172.30.0.0" "172.31.0.0/16"] != false) do={
    :error "FAIL: missing CIDR slash must be rejected"
}
:put "PASS: all S5M-Agent RouterOS IPv4 CIDR overlap self-tests passed."
