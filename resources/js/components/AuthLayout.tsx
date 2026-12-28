import type { ReactNode } from "react";
import { Head, Link } from "@inertiajs/react";
import { Flash } from "./ui";

/** Centered card for pages outside the app shell. */
export default function AuthLayout({
  title,
  intro,
  children,
}: {
  title: string;
  intro?: string;
  children: ReactNode;
}) {
  return (
    <main className="auth-shell">
      <Head title={title} />
      <Link href="/" className="brand">
        Taskboard
      </Link>
      <Flash />
      <section className="panel stack">
        <div>
          <h1>{title}</h1>
          {intro && <p className="muted">{intro}</p>}
        </div>
        {children}
      </section>
    </main>
  );
}
