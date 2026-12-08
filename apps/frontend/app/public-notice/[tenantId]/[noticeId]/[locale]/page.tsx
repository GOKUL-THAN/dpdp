import PublicNoticeClient from "./public-notice-client";

export const instant = false;

type PublicNoticePageProps = {
  params: Promise<{
    tenantId: string;
    noticeId: string;
    locale: string;
  }>;
};

export default async function PublicNoticePage({
  params,
}: PublicNoticePageProps) {
  const route = await params;
  return <PublicNoticeClient {...route} />;
}
