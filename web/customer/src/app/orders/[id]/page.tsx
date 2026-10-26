import type { Metadata } from "next";
import { Suspense } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import { OrderView } from "./order-view";

export const metadata: Metadata = { title: "Your order" };

export default async function OrderPage({ params }: PageProps<"/orders/[id]">) {
  const { id } = await params;
  return (
    <Suspense fallback={<Skeleton className="mx-auto h-96 max-w-5xl rounded-3xl" />}>
      <OrderView id={id} />
    </Suspense>
  );
}
