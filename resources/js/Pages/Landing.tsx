import { Head, Link } from "@inertiajs/react";
import type { Limits } from "../types";

export default function Landing({ freeLimits }: { freeLimits: Limits }) {
  return (
    <main className="landing">
      <Head title="Shared task boards for small teams" />
      <header className="landing-nav">
        <span className="brand">Taskboard</span>
        <nav className="actions" aria-label="Account">
          <Link href="/login">Sign in</Link>
          <Link href="/register" className="button">
            Create account
          </Link>
        </nav>
      </header>

      <section className="hero">
        <h1>Keep work visible and move it forward.</h1>
        <p>
          One board per workspace. Assign tasks, set due dates and see what your
          team is working on.
        </p>
        <Link href="/register" className="button">
          Start for free
        </Link>
      </section>

      <section className="plans" aria-label="Plans">
        <article className="panel">
          <h2>Free</h2>
          <p className="muted">For trying it out or a very small team.</p>
          <ul>
            <li>{freeLimits.tasks} tasks per workspace</li>
            <li>{freeLimits.members} members per workspace</li>
          </ul>
        </article>
        <article className="panel">
          <h2>Pro</h2>
          <p className="muted">For teams that have outgrown the free limits.</p>
          <ul>
            <li>Unlimited tasks</li>
            <li>Unlimited members</li>
          </ul>
        </article>
      </section>
    </main>
  );
}
