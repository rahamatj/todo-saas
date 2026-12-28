import type { ReactNode } from "react";
import { Head, Link, router, usePage } from "@inertiajs/react";
import { Flash, useShared } from "./ui";

/** Shell for signed-in pages. */
export default function AppLayout({
  title,
  children,
}: {
  title: string;
  children: ReactNode;
}) {
  const { user, workspace, workspaces } = useShared();
  const { url } = usePage();

  const link = (href: string, label: string) => (
    <Link href={href} aria-current={url.startsWith(href) ? "page" : undefined}>
      {label}
    </Link>
  );
  const base = workspace && `/w/${workspace.id}`;

  return (
    <div className="app-shell">
      <Head title={title} />
      <aside className="sidebar">
        <Link href="/" className="brand">
          Taskboard
        </Link>

        <select
          aria-label="Workspace"
          value={workspace?.id ?? ""}
          onChange={(event) =>
            router.get(
              event.target.value === "new"
                ? "/workspaces/new"
                : `/w/${event.target.value}/tasks`,
            )
          }
        >
          {!workspace && (
            <option value="" disabled>
              Choose a workspace
            </option>
          )}
          {workspaces.map((item) => (
            <option key={item.id} value={item.id}>
              {item.name}
            </option>
          ))}
          <option value="new">+ New workspace</option>
        </select>

        <nav aria-label="Main">
          {base && (
            <>
              {link(`${base}/tasks`, "Tasks")}
              {link(`${base}/members`, "Members")}
              {link(`${base}/billing`, "Plan & billing")}
              {workspace.role === "owner" && link(`${base}/settings`, "Settings")}
            </>
          )}
          {link("/account", "Your account")}
        </nav>

        <div className="sidebar-user">
          <strong>{user?.name}</strong>
          <span>{user?.email}</span>
          <button className="secondary" onClick={() => router.post("/logout")}>
            Sign out
          </button>
        </div>
      </aside>

      <main className="content">
        <Flash />
        {children}
      </main>
    </div>
  );
}
