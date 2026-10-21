import Link from "next/link";
import { Button } from "@/components/ui/button";

export default function NotFound() {
  return (
    <div className="flex flex-col items-center gap-3 py-24 text-center">
      <span className="text-6xl" aria-hidden="true">
        🧭
      </span>
      <h1 className="text-2xl font-extrabold">This aisle doesn&apos;t exist</h1>
      <p className="text-muted-foreground">The page you&apos;re looking for has moved or never was.</p>
      <Button asChild>
        <Link href="/">Back to the store</Link>
      </Button>
    </div>
  );
}
