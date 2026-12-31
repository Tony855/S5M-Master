# S5M-Agent RouterOS Complete Uninstaller
# Target: MikroTik RouterOS 7.25.3 (x86/AMD64 and supported architectures)
#
# Removes only resources created by scripts/install-s5m-agent-routeros.rsc:
#   - Container: s5m-agent
#   - Container mount list: s5m-agent-data
#   - Bridge ports and VLAN rows attached to br-s5m-agent
#   - VETH: veth-s5m-agent
#   - Gateway address attached to br-s5m-agent
#   - Installer NAT rule: s5m-agent-routeros-nat
#   - Bridge: br-s5m-agent
#
# IMPORTANT:
#   - This removes the container and its configuration.
#   - Persistent data (/s5m-agent/data or flash/s5m-agent/data),
#     container root directories, downloaded image layers, and files are
#     intentionally retained. Review and remove them manually only if desired.
#   - Review the resource names before running on a production router.
#
# Run:
#   /import file-name=routeros-agent-uninstall.rsc

:local containerName "s5m-agent";
:local bridgeName "br-s5m-agent";
:local vethName "veth-s5m-agent";
:local mountList "s5m-agent-data";
:local natComment "s5m-agent-routeros-nat";
:local errors 0;

:put "================================================";
:put " S5M-Agent RouterOS Complete Uninstaller";
:put "================================================";

# 1. Stop and remove the container before removing dependencies.
:put "[1/8] Stop and remove container...";
:foreach id in=[/container/find where name=$containerName] do={
    :do {
        /container/stop $id;
    } on-error={
        :put "Container stop returned an error; attempting removal.";
    };
    :delay 3s;
    /container/remove $id;
};
:if ([:len [/container/find where name=$containerName]] > 0) do={
    :put "ERROR: Container still exists. Dependent resources will not be removed.";
    :error "S5M-Agent container removal failed.";
};

# 2. Remove the dedicated mount-list entry.
:put "[2/8] Remove container mount list...";
:foreach id in=[/container/mounts/find where list=$mountList] do={
    /container/mounts/remove $id;
};

# 3. Remove VLAN rows and ports associated with the dedicated bridge.
:put "[3/8] Remove Bridge VLAN rows and ports...";
:foreach id in=[/interface/bridge/vlan/find where bridge=$bridgeName] do={
    /interface/bridge/vlan/remove $id;
};
:foreach id in=[/interface/bridge/port/find where bridge=$bridgeName] do={
    /interface/bridge/port/remove $id;
};

# 4. Remove the dedicated VETH.
:put "[4/8] Remove VETH...";
:foreach id in=[/interface/veth/find where name=$vethName] do={
    /interface/veth/remove $id;
};

# 5. Remove gateway addresses attached to the dedicated bridge only.
:put "[5/8] Remove Bridge gateway address...";
:foreach id in=[/ip/address/find where interface=$bridgeName] do={
    /ip/address/remove $id;
};

# 6. Remove the exact NAT rule created by the installer.
:put "[6/8] Remove installer NAT rule...";
:foreach id in=[/ip/firewall/nat/find where comment=$natComment] do={
    /ip/firewall/nat/remove $id;
};

# 7. Remove the dedicated bridge after its ports are gone.
:put "[7/8] Remove Bridge...";
:if ([:len [/interface/bridge/port/find where bridge=$bridgeName]] > 0) do={
    :put "ERROR: Bridge still has ports; refusing to remove it.";
    :set errors ($errors + 1);
} else={
    :foreach id in=[/interface/bridge/find where name=$bridgeName] do={
        /interface/bridge/remove $id;
    };
};

# 8. Verify every resource managed by this uninstaller.
:put "[8/8] Verify cleanup...";
:if ([:len [/container/find where name=$containerName]] > 0) do={
    :put "ERROR: Container remains.";
    :set errors ($errors + 1);
};
:if ([:len [/container/mounts/find where list=$mountList]] > 0) do={
    :put "ERROR: Mount list remains.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/bridge/vlan/find where bridge=$bridgeName]] > 0) do={
    :put "ERROR: Bridge VLAN rows remain.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/bridge/port/find where bridge=$bridgeName]] > 0) do={
    :put "ERROR: Bridge ports remain.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/veth/find where name=$vethName]] > 0) do={
    :put "ERROR: VETH remains.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/address/find where interface=$bridgeName]] > 0) do={
    :put "ERROR: IP address remains on dedicated Bridge.";
    :set errors ($errors + 1);
};
:if ([:len [/ip/firewall/nat/find where comment=$natComment]] > 0) do={
    :put "ERROR: Installer NAT rule remains.";
    :set errors ($errors + 1);
};
:if ([:len [/interface/bridge/find where name=$bridgeName]] > 0) do={
    :put "ERROR: Bridge remains.";
    :set errors ($errors + 1);
};

:put "------------------------------------------------";
:if ($errors = 0) do={
    :put "SUCCESS: All S5M-Agent configuration resources removed.";
    :put "Persistent data and image/root directories were retained.";
} else={
    :put ("FAILED: " . $errors . " verification check(s) failed.");
    :error "S5M-Agent cleanup incomplete; inspect the errors above.";
};
:put "================================================";
:put "Uninstaller finished.";
