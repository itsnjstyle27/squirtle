import type { Metadata } from "next";
import { RidersView } from "./riders-view";

export const metadata: Metadata = { title: "Riders" };

export default function Page() {
  return <RidersView />;
}
