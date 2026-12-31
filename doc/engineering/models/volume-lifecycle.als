// Models: ../03_DOMAIN.md, ../11_TRANSPORTS.md
// Checks: C-01, C-02, C-05, C-06, J-01, J-02, J-03, EP-05

module volume_lifecycle

enum HostRole { SERVER, CLIENT }
enum VolumeStatus { INITIAL, PUBLISHED, CONNECTED, STAGED, MOUNTED }
enum Transport { ISCSI, NVMEOF_TCP }
enum ZvolState { ABSENT, PRESENT }

sig Path {}

sig Host {
  role: one HostRole
}

sig Volume {
  var status: lone VolumeStatus,
  var serverHost: lone Host,
  var clientHost: lone Host,
  // Models the active export transport. CreateVolume may record a creation-time
  // transport preference that is preserved until the first PublishVolume.
  var transport: lone Transport,
  var stagingPath: lone Path,
  var targetPaths: set Path,
  var zvolState: lone ZvolState
}

one sig Cluster {
  var hosts: set Host,
  var volumes: set Volume
}

pred init {
  no Cluster.volumes
  all v: Volume |
    no v.status and no v.serverHost and no v.clientHost and
    no v.transport and no v.stagingPath and no v.targetPaths and no v.zvolState
  // Require at least one SERVER and one CLIENT host at start for journeys.
  some h: Cluster.hosts | h.role = SERVER
  some h: Cluster.hosts | h.role = CLIENT
}

pred unchangedVolume[v: Volume] {
  v.status' = v.status
  v.serverHost' = v.serverHost
  v.clientHost' = v.clientHost
  v.transport' = v.transport
  v.stagingPath' = v.stagingPath
  v.targetPaths' = v.targetPaths
  v.zvolState' = v.zvolState
}

pred unchangedOtherVolumes[v: Volume] {
  all other: Volume - v | unchangedVolume[other]
}

pred createVolume[v: Volume] {
  v not in Cluster.volumes
  Cluster.volumes' = Cluster.volumes + v
  Cluster.hosts' = Cluster.hosts
  v.status' = INITIAL
  no v.serverHost'
  no v.clientHost'
  no v.transport'
  no v.stagingPath'
  no v.targetPaths'
  v.zvolState' = ABSENT
  unchangedOtherVolumes[v]
}

pred pinServerHost[v: Volume, s: Host] {
  v in Cluster.volumes
  s in Cluster.hosts and s.role = SERVER
  v.status = INITIAL
  no v.serverHost
  v.zvolState = ABSENT
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  v.status' = INITIAL
  v.serverHost' = s
  v.zvolState' = ABSENT
  v.clientHost' = v.clientHost
  v.transport' = v.transport
  v.stagingPath' = v.stagingPath
  v.targetPaths' = v.targetPaths
  unchangedOtherVolumes[v]
}

pred unpinServerHost[v: Volume] {
  v in Cluster.volumes
  v.status = INITIAL
  some v.serverHost
  v.zvolState = ABSENT
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  v.status' = INITIAL
  no v.serverHost'
  v.zvolState' = ABSENT
  v.clientHost' = v.clientHost
  v.transport' = v.transport
  v.stagingPath' = v.stagingPath
  v.targetPaths' = v.targetPaths
  unchangedOtherVolumes[v]
}

pred publishVolume[v: Volume, s: Host, t: Transport] {
  v in Cluster.volumes
  s in Cluster.hosts and s.role = SERVER
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when already PUBLISHED or higher with matching server and transport (C-01).
    (v.status in PUBLISHED + CONNECTED + STAGED + MOUNTED and v.serverHost = s and v.transport = t and unchangedVolume[v])
    or
    // Transition INITIAL -> PUBLISHED, lazily creating Zvol and pinning serverHost (C-06).
    (
      v.status = INITIAL
      and (no v.serverHost or v.serverHost = s)
      and v.status' = PUBLISHED
      and v.serverHost' = s
      and v.transport' = t
      and v.zvolState' = PRESENT
      and v.clientHost' = v.clientHost
      and v.stagingPath' = v.stagingPath
      and v.targetPaths' = v.targetPaths
    )
  )
  unchangedOtherVolumes[v]
}

pred unpublishVolume[v: Volume] {
  v in Cluster.volumes
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when already INITIAL (C-01).
    (v.status = INITIAL and unchangedVolume[v])
    or
    // Transition PUBLISHED -> INITIAL while keeping serverHost pinned and Zvol PRESENT (C-06).
    (
      v.status = PUBLISHED
      and v.status' = INITIAL
      and v.serverHost' = v.serverHost
      and v.zvolState' = v.zvolState
      and no v.transport'
      and no v.clientHost'
      and no v.stagingPath'
      and no v.targetPaths'
    )
  )
  unchangedOtherVolumes[v]
}

pred connectVolume[v: Volume, c: Host] {
  v in Cluster.volumes
  c in Cluster.hosts and c.role = CLIENT
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when already CONNECTED or higher to the same CLIENT host (C-01).
    (v.status in CONNECTED + STAGED + MOUNTED and v.clientHost = c and unchangedVolume[v])
    or
    // Transition PUBLISHED -> CONNECTED for a single CLIENT host (C-02).
    (
      v.status = PUBLISHED
      and v.status' = CONNECTED
      and v.clientHost' = c
      and v.serverHost' = v.serverHost
      and v.transport' = v.transport
      and v.zvolState' = v.zvolState
      and v.stagingPath' = v.stagingPath
      and v.targetPaths' = v.targetPaths
    )
  )
  unchangedOtherVolumes[v]
}

pred disconnectVolume[v: Volume] {
  v in Cluster.volumes
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when already PUBLISHED (C-01).
    (v.status = PUBLISHED and unchangedVolume[v])
    or
    // Transition CONNECTED -> PUBLISHED; forbidden while STAGED or MOUNTED.
    (
      v.status = CONNECTED
      and v.status' = PUBLISHED
      and no v.clientHost'
      and v.serverHost' = v.serverHost
      and v.transport' = v.transport
      and v.zvolState' = v.zvolState
      and no v.stagingPath'
      and no v.targetPaths'
    )
  )
  unchangedOtherVolumes[v]
}

pred stageVolume[v: Volume, p: Path] {
  v in Cluster.volumes
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when already STAGED or MOUNTED at the same Staging Path (C-01).
    (v.status in STAGED + MOUNTED and v.stagingPath = p and unchangedVolume[v])
    or
    // Transition CONNECTED -> STAGED.
    (
      v.status = CONNECTED
      and v.status' = STAGED
      and v.stagingPath' = p
      and v.serverHost' = v.serverHost
      and v.clientHost' = v.clientHost
      and v.transport' = v.transport
      and v.zvolState' = v.zvolState
      and no v.targetPaths'
    )
  )
  unchangedOtherVolumes[v]
}

pred unstageVolume[v: Volume] {
  v in Cluster.volumes
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when already CONNECTED (C-01).
    (v.status = CONNECTED and unchangedVolume[v])
    or
    // Transition STAGED -> CONNECTED; forbidden while MOUNTED.
    (
      v.status = STAGED
      and v.status' = CONNECTED
      and no v.stagingPath'
      and v.serverHost' = v.serverHost
      and v.clientHost' = v.clientHost
      and v.transport' = v.transport
      and v.zvolState' = v.zvolState
      and no v.targetPaths'
    )
  )
  unchangedOtherVolumes[v]
}

pred mountVolume[v: Volume, p: Path] {
  v in Cluster.volumes
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  v.status in STAGED + MOUNTED
  (
    // Idempotent repeat when already mounted at this Target Path (C-01).
    (p in v.targetPaths and unchangedVolume[v])
    or
    // Add Target Path (multiple bind mounts allowed on the single CLIENT host, C-02).
    (
      p not in v.targetPaths
      and p != v.stagingPath
      and v.status' = MOUNTED
      and v.targetPaths' = v.targetPaths + p
      and v.serverHost' = v.serverHost
      and v.clientHost' = v.clientHost
      and v.transport' = v.transport
      and v.stagingPath' = v.stagingPath
      and v.zvolState' = v.zvolState
    )
  )
  unchangedOtherVolumes[v]
}

pred unmountVolume[v: Volume, p: Path] {
  v in Cluster.volumes
  Cluster.volumes' = Cluster.volumes
  Cluster.hosts' = Cluster.hosts
  (
    // Idempotent repeat when path is not mounted (C-01).
    (p not in v.targetPaths and unchangedVolume[v])
    or
    // Remove Target Path; return to STAGED when removing the last path.
    (
      p in v.targetPaths
      and v.targetPaths' = v.targetPaths - p
      and (no v.targetPaths' implies v.status' = STAGED else v.status' = MOUNTED)
      and v.serverHost' = v.serverHost
      and v.clientHost' = v.clientHost
      and v.transport' = v.transport
      and v.stagingPath' = v.stagingPath
      and v.zvolState' = v.zvolState
    )
  )
  unchangedOtherVolumes[v]
}

pred deleteVolume[v: Volume] {
  v in Cluster.volumes
  v.status = INITIAL
  Cluster.volumes' = Cluster.volumes - v
  Cluster.hosts' = Cluster.hosts
  no v.status'
  no v.serverHost'
  no v.clientHost'
  no v.transport'
  no v.stagingPath'
  no v.targetPaths'
  no v.zvolState'
  unchangedOtherVolumes[v]
}

pred registerHost[h: Host] {
  h not in Cluster.hosts
  Cluster.hosts' = Cluster.hosts + h
  Cluster.volumes' = Cluster.volumes
  all v: Volume | unchangedVolume[v]
}

pred deleteHost[h: Host] {
  h in Cluster.hosts
  // Enforce host referential integrity (C-05).
  no v: Cluster.volumes | v.serverHost = h or v.clientHost = h
  Cluster.hosts' = Cluster.hosts - h
  Cluster.volumes' = Cluster.volumes
  all v: Volume | unchangedVolume[v]
}

pred stutter {
  Cluster.hosts' = Cluster.hosts
  Cluster.volumes' = Cluster.volumes
  all v: Volume | unchangedVolume[v]
}

fact traces {
  init
  always (
    (some v: Volume | createVolume[v])
    or (some v: Volume, s: Host | pinServerHost[v, s])
    or (some v: Volume | unpinServerHost[v])
    or (some v: Volume, s: Host, t: Transport | publishVolume[v, s, t])
    or (some v: Volume | unpublishVolume[v])
    or (some v: Volume, c: Host | connectVolume[v, c])
    or (some v: Volume | disconnectVolume[v])
    or (some v: Volume, p: Path | stageVolume[v, p])
    or (some v: Volume | unstageVolume[v])
    or (some v: Volume, p: Path | mountVolume[v, p])
    or (some v: Volume, p: Path | unmountVolume[v, p])
    or (some v: Volume | deleteVolume[v])
    or (some h: Host | registerHost[h])
    or (some h: Host | deleteHost[h])
    or stutter
  )
}

// Sanity runs (expect 1) proving key journeys and states are reachable.
run canCompleteLifecycle {
  some v: Volume, p1, p2: Path |
    p1 != p2
    and eventually (
      v in Cluster.volumes
      and v.status = MOUNTED
      and p1 in v.targetPaths
      and p2 in v.targetPaths
      and eventually (v not in Cluster.volumes)
    )
} for 1 Volume, 2 Host, 3 Path, 13 steps expect 1

run canRepublishPinnedVolume {
  some v: Volume, s: Host, t1, t2: Transport |
    s.role = SERVER and t1 != t2
    and eventually (
      v in Cluster.volumes and v.status = PUBLISHED and v.serverHost = s and v.transport = t1
      and after eventually (
        v in Cluster.volumes and v.status = INITIAL and v.serverHost = s and v.zvolState = PRESENT
        and after eventually (
          v in Cluster.volumes and v.status = PUBLISHED and v.serverHost = s and v.transport = t2
          and after eventually (v not in Cluster.volumes)
        )
      )
    )
} for 1 Volume, 2 Host, 1 Path, 7 steps expect 1

run canPinThenPublish {
  some v: Volume, s: Host, t: Transport |
    s.role = SERVER
    and eventually (
      v in Cluster.volumes and v.status = INITIAL and v.serverHost = s and v.zvolState = ABSENT
      and after eventually (
        v in Cluster.volumes and v.status = PUBLISHED and v.serverHost = s and v.transport = t and v.zvolState = PRESENT
      )
    )
} for 1 Volume, 2 Host, 1 Path, 5 steps expect 1

run canUnpinAndRepublishElsewhere {
  some v: Volume, s1, s2: Host, t: Transport |
    s1 != s2 and s1.role = SERVER and s2.role = SERVER
    and eventually (
      v in Cluster.volumes and v.status = INITIAL and v.serverHost = s1 and v.zvolState = ABSENT
      and after eventually (
        v in Cluster.volumes and v.status = INITIAL and no v.serverHost and v.zvolState = ABSENT
        and after eventually (
          v in Cluster.volumes and v.status = PUBLISHED and v.serverHost = s2 and v.transport = t and v.zvolState = PRESENT
        )
      )
    )
} for 1 Volume, 3 Host, 1 Path, 6 steps expect 1

run canDeleteUnreferencedHost {
  some h: Host, v: Volume |
    h.role = CLIENT
    and h in Cluster.hosts
    and eventually (
      v in Cluster.volumes and v.clientHost = h
      and eventually (h not in Cluster.hosts)
    )
} for 1 Volume, 2 Host, 1 Path, 7 steps expect 1

// Invariant checks (expect 0).
assert hostReferentialIntegrity {
  always (
    all v: Cluster.volumes |
      (some v.serverHost implies v.serverHost in Cluster.hosts)
      and (some v.clientHost implies v.clientHost in Cluster.hosts)
  )
}
check hostReferentialIntegrity for 2 Volume, 3 Host, 2 Path, 6 steps expect 0

assert singleClientAndRoleSeparation {
  always (
    all v: Cluster.volumes |
      (some v.serverHost implies v.serverHost.role = SERVER)
      and (some v.clientHost implies v.clientHost.role = CLIENT)
      and lone v.clientHost
  )
}
check singleClientAndRoleSeparation for 2 Volume, 3 Host, 2 Path, 6 steps expect 0

assert pinnedServerAndZvolConsistency {
  always (
    all v: Cluster.volumes |
      (v.zvolState = PRESENT implies some v.serverHost)
      and ((v in Cluster.volumes' and v.zvolState = PRESENT) implies (v.zvolState' = PRESENT and v.serverHost' = v.serverHost))
      and ((v in Cluster.volumes' and some v.serverHost and some v.serverHost') implies v.serverHost' = v.serverHost)
  )
}
check pinnedServerAndZvolConsistency for 2 Volume, 3 Host, 2 Path, 6 steps expect 0

assert layerStateConsistency {
  always (
    all v: Cluster.volumes |
      (v.status = INITIAL implies (no v.transport and no v.clientHost and no v.stagingPath and no v.targetPaths))
      and (v.status = PUBLISHED implies (some v.serverHost and v.zvolState = PRESENT and some v.transport and no v.clientHost and no v.stagingPath and no v.targetPaths))
      and (v.status = CONNECTED implies (some v.serverHost and v.zvolState = PRESENT and some v.transport and some v.clientHost and no v.stagingPath and no v.targetPaths))
      and (v.status = STAGED implies (some v.serverHost and v.zvolState = PRESENT and some v.transport and some v.clientHost and some v.stagingPath and no v.targetPaths))
      and (v.status = MOUNTED implies (some v.serverHost and v.zvolState = PRESENT and some v.transport and some v.clientHost and some v.stagingPath and some v.targetPaths))
  )
}
check layerStateConsistency for 2 Volume, 3 Host, 2 Path, 6 steps expect 0

assert disconnectNeverOrphansStageOrMount {
  always (
    all v: Cluster.volumes |
      (v in Cluster.volumes' and v.status in STAGED + MOUNTED)
        implies (some v.clientHost' and v.clientHost' = v.clientHost)
  )
}
check disconnectNeverOrphansStageOrMount for 2 Volume, 3 Host, 2 Path, 6 steps expect 0

assert deleteRequiresInitial {
  always (
    all v: Volume |
      (v in Cluster.volumes and v not in Cluster.volumes') implies v.status = INITIAL
  )
}
check deleteRequiresInitial for 2 Volume, 3 Host, 2 Path, 6 steps expect 0
