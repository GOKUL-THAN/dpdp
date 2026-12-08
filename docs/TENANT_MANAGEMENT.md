# Enterprise Tenant and Organisation Management

## Tenant Model

A tenant is the primary isolation boundary. It owns organisations, branches, departments, employees, memberships, entitlements and tenant configuration.

## Organisation Structures

The organisation model supports:

- A single legal entity with no parent.
- An enterprise hierarchy through `parent_organisation_id`.
- Multiple branches by country and jurisdiction.
- Department hierarchies through `parent_department_id`.
- Employees assigned to organisations, branches and departments.

## Tenant Registration

Authenticated users can register a tenant and receive an initial organisation and `tenant-owner` membership.

## Tenant Switching

Tenant switching is approved only by a membership check. The API requires `X-Tenant-ID` for tenant-owned operations. A subject cannot switch to or operate within a tenant without an active membership.

## Isolation

Every tenant-owned table contains `tenant_id`. Transactions set `app.tenant_id` and RLS policies permit only the current tenant context.

The application performs membership and resource checks in addition to PostgreSQL RLS. Cross-tenant identifiers return not-found or forbidden responses rather than cross-tenant data.

## Plans and Entitlements

Subscription plans define organisation, branch, department and employee limits and a feature map. Tenant entitlements record effective feature enablement and source.

## Screens

- `/dashboard`: tenant-specific status and counts.
- `/organizations`: organisation, branch, department and employee management.
- `/organizations/register`: tenant registration.
- `/organizations/settings`: tenant profile and residency configuration.
