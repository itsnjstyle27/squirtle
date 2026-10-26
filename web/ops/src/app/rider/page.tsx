import type { Metadata } from "next";
import { RiderApp } from "./rider-view";

export const metadata: Metadata = { title: "Rider app" };

export default function Page() {
  return <RiderApp />;
}
