# Tenant seam
Use one project-owned TenantContext to resolve the active tenant.
Scope tenant-owned reads and writes through that seam, including jobs and APIs.
Replace TenantBoundaryTest's failing stub with a test per tenant model:
create tenants A and B, then prove A cannot read or mutate B's records.
Do not clear the foundations gate until the real two-tenant tests pass.
