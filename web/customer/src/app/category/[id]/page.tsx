import { CategoryView } from "./category-view";

export default async function CategoryPage({ params }: PageProps<"/category/[id]">) {
  const { id } = await params;
  return <CategoryView id={id} />;
}
