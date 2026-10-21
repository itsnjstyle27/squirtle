import type { Metadata } from "next";
import { PayView } from "./pay-view";

export const metadata: Metadata = { title: "Squirtle Pay (sandbox)" };

export default async function PayPage({ params }: PageProps<"/pay/[intentId]">) {
  const { intentId } = await params;
  return <PayView intentId={intentId} />;
}
