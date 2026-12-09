## Threats

Each threat follows the same shape: what it is, how it is carried out, what
mitigates it (✅ in the design, ⚠️recommended or depends on the operator), and
the risk that remains.

| ID | Threat | Residual risk |
| --- | --- | --- |
| T1 | Man-in-the-middle on core ⇄ provider traffic | Low |
| T2 | CA compromise | Medium |
| T3 | Rogue provider registration | Low |
| T4 | Provider impersonation | Low |
| T5 | Supply chain attack through provider dependencies | Medium |
| T6 | Denial of service through certificate issuance | Medium |
| T7 | Secrets at rest | Medium |
| T8 | Malicious secret injection | Medium |
| T9 | RBAC misconfiguration | Medium |
| T10 | Certificate rotation failure | Low |

### T1: Man-in-the-middle on core ⇄ provider traffic

An attacker intercepts traffic between the core and a provider middleware to steal
secrets in transit.

**How:** a network position between the pods, ARP spoofing or DNS hijacking
inside the cluster, compromised network infrastructure.

**Mitigations:**
- ✅ Mutual TLS is the default for every network path. Cleartext and
  unauthenticated compositions are development-only: they need an explicit
  controller flag and set an `Insecure` condition on the runtime config. The IPC
  composition has no network path to intercept.
- ✅ Mutual authentication prevents impersonation of either side.
- ✅ Both bindings use the same transport composition, and generator calls use
  the same connection as store calls.
- ✅ Server SANs are derived from the runtime config address and verified.
- ⚠️NetworkPolicies should restrict the paths. The provider chart ships a
  default policy that allows ingress only from the ESO controller.

**Residual risk:** Low, with NetworkPolicies in place.

### T2: CA compromise

An attacker obtains a CA private key and issues arbitrary certificates.

**How:** compromise the cert-controller pod, read Secrets in the ESO
namespace, compromise the API server.

**Mitigations:**
- ✅ CA keys exist only in the ESO namespace and only cert-controller reads
  them. The core controller does not need them. A provider middleware cannot
  read them unless it holds credential access in that namespace (T19).
- ✅ One CA per runtime config: a leaked key affects one provider middleware, not all of them.
- ✅ Strict RBAC on the ESO namespace.
- ⚠️Keep CA keys in a KMS or HSM through the `External` issuer.

**Impact:** High for the affected runtime config, not a full compromise of provider
authentication.
**Residual risk:** Medium, depending on cluster hardening.
