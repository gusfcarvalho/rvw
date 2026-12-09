### T1: Man-in-the-Middle Attack on gRPC Communication

**Threat:** Attacker intercepts communication between ESO Core and provider to steal secrets in transit.

**Attack Vector:**
- Network position between ESO Core and provider pods
- ARP spoofing or DNS hijacking within cluster
- Compromised network infrastructure

**Mitigation:**
- ✅ mTLS enforced for all ESO-to-provider communication
- ✅ Mutual authentication prevents impersonation
- ✅ Certificate validation ensures proper identity
- ⚠️NetworkPolicies should be configured to restrict communication paths

**Residual Risk:** Low (with proper NetworkPolicy configuration)

---

### T2: Certificate Authority Compromise

**Threat:** Attacker gains access to CA private key and can issue arbitrary certificates.

**Attack Vector:**
- Compromise ESO Core pod
- Direct access to ESO namespace secrets
- Kubernetes API server compromise

**Mitigation:**
- ✅ CA private key only stored in ESO namespace
- ✅ CA private key never distributed to provider namespaces
- ✅ Strict RBAC limits access to ESO namespace
- ⚠️Consider using external system for CA key storage (KMS/HSM)

**Impact:** Critical - full compromise of provider authentication

**Residual Risk:** Medium (depends on cluster hardening)

---

### T3: Rogue Provider Registration

**Threat:** Attacker deploys malicious provider and gets ESO to communicate with it.

**Attack Vector:**
- Deploy service with `external-secrets.io/provider: "true"` label
- ESO generates certificates for the rogue service
- Create Provider resource pointing to rogue service
- Intercept or manipulate secret requests

**Mitigation:**
- ✅ Provider-specific configuration still required (can't serve AWS secrets without AWS credentials)
- ✅ RBAC controls who can create Provider resources
- ⚠️Consider admission webhook to validate Provider resources
- ⚠️Monitor for unexpected service labels

**Impact:** Low - attacker can't access external secrets without proper credentials. Provider impersonation may be a DOS vector.

**Residual Risk:** Low

---
