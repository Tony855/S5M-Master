# S5M-Agent RouterOS CIDR function diagnostic
# Read-only: exercises the CIDR function and prints its arguments/intermediate values.
# No RouterOS configuration is changed.

:local cidrOverlaps do={
    :local firstText [:tostr $1]
    :local secondText [:tostr $2]
    :put ("FUNC firstText=" . $firstText . " secondText=" . $secondText)
    :local firstColon [:find $firstText ":"]
    :local secondColon [:find $secondText ":"]
    :put ("FUNC colon types=" . [:typeof $firstColon] . "," . [:typeof $secondColon])
    :if (([:typeof $firstColon] != "nothing") || ([:typeof $secondColon] != "nothing")) do={
        :put "FUNC rejected IPv6"
        :return false
    }
    :local firstSlash [:find $firstText "/"]
    :local secondSlash [:find $secondText "/"]
    :put ("FUNC firstSlash=" . $firstSlash . " secondSlash=" . $secondSlash)
    :if (([:typeof $firstSlash] = "nothing") || ([:typeof $secondSlash] = "nothing")) do={
        :put "FUNC rejected missing slash"
        :return false
    }
    :local firstPrefix [:tonum [:pick $firstText ($firstSlash + 1) [:len $firstText]]]
    :local secondPrefix [:tonum [:pick $secondText ($secondSlash + 1) [:len $secondText]]]
    :put ("FUNC prefixes=" . $firstPrefix . "," . $secondPrefix)
    :if (($firstPrefix < 0) || ($firstPrefix > 32) || ($secondPrefix < 0) || ($secondPrefix > 32)) do={
        :put "FUNC rejected prefix"
        :return false
    }
    :local firstIP [:toip [:pick $firstText 0 $firstSlash]]
    :local secondIP [:toip [:pick $secondText 0 $secondSlash]]
    :put ("FUNC IPs=" . $firstIP . "," . $secondIP . " types=" . [:typeof $firstIP] . "," . [:typeof $secondIP])
    :if (([:typeof $firstIP] != "ip") || ([:typeof $secondIP] != "ip")) do={
        :put "FUNC rejected IP type"
        :return false
    }
    :local firstMask (255.255.255.255 << (32 - $firstPrefix))
    :local secondMask (255.255.255.255 << (32 - $secondPrefix))
    :local firstNetwork ($firstIP & $firstMask)
    :local secondNetwork ($secondIP & $secondMask)
    :local firstAgainstSecond ($firstNetwork & $secondMask)
    :local secondAgainstFirst ($secondNetwork & $firstMask)
    :local firstMatch ($firstAgainstSecond = $secondNetwork)
    :local secondMatch ($secondAgainstFirst = $firstNetwork)
    :put ("FUNC masks=" . $firstMask . "," . $secondMask)
    :put ("FUNC networks=" . $firstNetwork . "," . $secondNetwork)
    :put ("FUNC cross=" . $firstAgainstSecond . "," . $secondAgainstFirst)
    :put ("FUNC matches=" . $firstMatch . "," . $secondMatch)
    :return ($firstMatch || $secondMatch)
}

:local result [$cidrOverlaps "172.30.250.0/24" "172.30.0.0/16"]
:put ("CALL result=" . $result . " type=" . [:typeof $result])
:if ($result = true) do={
    :put "PASS: function call reports overlap"
} else={
    :put "FAIL: function call reports no overlap"
}
:put "Diagnostic complete; no router configuration was changed."
