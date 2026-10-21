import type { Metadata } from "next";
import { OrdersView } from "./orders-view";

export const metadata: Metadata = { title: "My orders" };

export default function OrdersPage() {
  return <OrdersView />;
}
