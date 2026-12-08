import IndividualRightsPortal from "./portal";

export const instant = false;

export default async function IndividualRightsPage({
  params,
}: {
  params: Promise<{ tenantId: string; organisationId: string }>;
}) {
  const route = await params;
  return <IndividualRightsPortal {...route} />;
}
