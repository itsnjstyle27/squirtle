import { ChevronDown, Mail, Phone } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

export const metadata: Metadata = { title: "Help & support" };

const faqs: { topic: string; items: { q: string; a: string }[] }[] = [
  {
    topic: "Orders & delivery",
    items: [
      {
        q: "How fast will my order arrive?",
        a: "Your nearest dark store packs the order in a few minutes and a rider brings it over. The header shows the estimate for your location, and the order page counts down from the moment you place the order.",
      },
      {
        q: "Can I cancel my order?",
        a: "Yes, until the store packs it. Open the order and tap Cancel order. Anything you paid is refunded to your original payment method. After packing the order is already on its way.",
      },
      {
        q: "What is the delivery code?",
        a: "When a rider is assigned you get a 4-digit code on the order page. Share it with the rider only when they reach your door: it confirms the order went to the right person.",
      },
      {
        q: "Can I leave instructions for the rider?",
        a: "Yes. At checkout pick instructions like Avoid ringing the bell or Leave at the door, and add a short note such as which gate to use.",
      },
    ],
  },
  {
    topic: "Payments & refunds",
    items: [
      {
        q: "Which payment methods can I use?",
        a: "Pay online with UPI, a card or net banking, or choose Cash on delivery and pay the rider when the order arrives. Squirtle is a sandbox: no real money ever moves.",
      },
      {
        q: "An item was missing or damaged. What do I do?",
        a: "Open the delivered order and tap Report an issue within 48 hours. Pick the items and what went wrong; online payments are refunded to the original method right away. If the store could not find an item while packing, you are refunded automatically.",
      },
      {
        q: "What are the delivery, handling and small cart charges?",
        a: "Delivery is free on orders of ₹199 or more, otherwise ₹25. Every order has a ₹4 handling charge for packing and store costs. Orders below ₹99 have a ₹20 small cart charge, and orders between 11 pm and 6 am a ₹15 late night fee. The cart shows the exact bill before you pay.",
      },
      {
        q: "How do coupons work?",
        a: "Open Coupons & offers in your cart. Each offer shows how much it saves on your cart, or what you need to add to unlock it. WELCOME100 works on your first order only.",
      },
    ],
  },
  {
    topic: "Account",
    items: [
      { q: "How do I sign in?", a: "Enter your email and we send a one-time code. In this demo the code appears on screen." },
      { q: "How do I change my address?", a: "Go to My account to add, edit or delete saved addresses, including floor, landmark and a receiver's phone number." },
    ],
  },
];

export default function HelpPage() {
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6">
      <div>
        <h1 className="text-2xl font-extrabold">Help & support</h1>
        <p className="text-sm text-muted-foreground">
          Answers to common questions. For a specific order, open it from{" "}
          <Link href="/orders" className="font-semibold text-primary hover:underline">
            My orders
          </Link>
          .
        </p>
      </div>
      {faqs.map((section) => (
        <section key={section.topic} aria-label={section.topic}>
          <h2 className="mb-2 font-extrabold">{section.topic}</h2>
          <div className="flex flex-col divide-y rounded-2xl border bg-card">
            {section.items.map((f) => (
              <details key={f.q} className="group p-4">
                <summary className="flex cursor-pointer list-none items-center justify-between gap-3 text-sm font-semibold">
                  {f.q}
                  <ChevronDown className="size-4 shrink-0 transition-transform group-open:rotate-180" />
                </summary>
                <p className="mt-2 text-sm leading-6 text-muted-foreground">{f.a}</p>
              </details>
            ))}
          </div>
        </section>
      ))}
      <section className="rounded-2xl border bg-card p-4 text-sm">
        <h2 className="mb-2 font-extrabold">Still need help?</h2>
        <p className="flex items-center gap-2 text-muted-foreground">
          <Mail className="size-4" /> support@squirtle.example (sandbox)
        </p>
        <p className="mt-1 flex items-center gap-2 text-muted-foreground">
          <Phone className="size-4" /> 1800 000 0000 (sandbox)
        </p>
      </section>
    </div>
  );
}
