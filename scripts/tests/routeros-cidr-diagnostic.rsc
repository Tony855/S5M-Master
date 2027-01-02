# S5M-Agent RouterOS IPv4 CIDR diagnostic
# Read-only: prints intermediate RouterOS values/types; changes no configuration.

:local firstText "172.30.250.0/24"
:local secondText "172.30.0.0/16"
:local firstSlash [:find $firstText "/"]
:local secondSlash [:find $secondText "/"]
:local firstPrefix [:tonum [:pick $firstText ($firstSlash + 1) [:len $firstText]]]
:local secondPrefix [:tonum [:pick $secondText ($secondSlash + 1) [:len $secondText]]]
:local firstIP [:toip [:pick $firstText 0 $firstSlash]]
:local secondIP [:toip [:pick $secondText 0 $secondSlash]]
:local firstMask (255.255.255.255 << (32 - $firstPrefix))
:local secondMask (255.255.255.255 << (32 - $secondPrefix))
:local firstNetwork ($firstIP & $firstMask)
:local secondNetwork ($secondIP & $secondMask)
:local firstAgainstSecond ($firstNetwork & $secondMask)
:local secondAgainstFirst ($secondNetwork & $firstMask)

:put ("firstIP=" . $firstIP . " type=" . [:typeof $firstIP])
:put ("secondIP=" . $secondIP . " type=" . [:typeof $secondIP])
:put ("firstMask=" . $firstMask . " type=" . [:typeof $firstMask])
:put ("secondMask=" . $secondMask . " type=" . [:typeof $secondMask])
:put ("firstNetwork=" . $firstNetwork . " type=" . [:typeof $firstNetwork])
:put ("secondNetwork=" . $secondNetwork . " type=" . [:typeof $secondNetwork])
:put ("firstNetwork & secondMask=" . $firstAgainstSecond . " type=" . [:typeof $firstAgainstSecond])
:put ("secondNetwork & firstMask=" . $secondAgainstFirst . " type=" . [:typeof $secondAgainstFirst])
:put ("firstAgainstSecond equals secondNetwork=" . ($firstAgainstSecond = $secondNetwork))
:put ("secondAgainstFirst equals firstNetwork=" . ($secondAgainstFirst = $firstNetwork))
:put "Diagnostic complete; no router configuration was changed."
