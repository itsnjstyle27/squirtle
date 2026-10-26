import type { Metadata } from "next";
import { ProductView } from "./product-view";

export const metadata: Metadata = { title: "Product" };

export default async function ProductPage({ params }: PageProps<"/product/[id]">) {
  const { id } = await params;
  return <ProductView id={id} />;
}
