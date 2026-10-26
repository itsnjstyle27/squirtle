import { Suspense } from "react";
import { ProductGrid } from "@/components/product-grid";
import { CategoryView } from "./category-view";

export default async function CategoryPage({ params }: PageProps<"/category/[id]">) {
  const { id } = await params;
  return (
    <Suspense fallback={<ProductGrid loading />}>
      <CategoryView id={id} />
    </Suspense>
  );
}
