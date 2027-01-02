# ADR-0036: Immediate updates

Date: 2027-01-02. Status: accepted. Changes the interval and the moment of [ADR-0034](0034-automatic-updates.md) and the update of a shared server in [ADR-0035](0035-one-server-for-every-session.md).

## Context

A release reached a machine up to 6 hours later, and the session that found it kept the old version. A shared server kept it until someone restarted it.

## Decision

- All processes of a state directory together check at most every 5 minutes. A check is one small request; the archive is downloaded only when there is a newer release.
- A server also checks before it serves. When it installs a release, that release serves the session. This may delay a start by at most 10 seconds; after that the installed version serves, and the check runs again in the background.
- A shared server changes to an installed version by itself as soon as none of its tasks is queued, running or paused.
- On Linux and macOS the new version replaces the process. Windows cannot do that, so the old process stays as the parent of the new one and passes the streams on. There is never more than one such parent.
- A session over stdio that is already open keeps its version, as before.

## Consequences

- Without network, one start every 5 minutes waits for the request to fail, 10 seconds at most.
- Changing the version of a shared server closes the connections of its sessions. Their clients have to connect again.
- Versions up to 0.1.11 still find their next release at their own pace, up to 6 hours.
