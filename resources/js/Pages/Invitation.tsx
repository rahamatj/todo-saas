import { Link, router } from "@inertiajs/react";
import AuthLayout from "../components/AuthLayout";
import { useShared } from "../components/ui";
import type { Invite } from "../types";

export default function Invitation({ invite }: { invite: Invite }) {
  const { user } = useShared();

  if (!invite) {
    return (
      <AuthLayout
        title="Invitation not available"
        intro="It has expired, been revoked or already been used. Ask for a new one."
      >
        <Link href="/">Go home</Link>
      </AuthLayout>
    );
  }

  return (
    <AuthLayout
      title={`Join ${invite.workspace}`}
      intro={`This invitation is for ${invite.email}.`}
    >
      {!user && (
        <div className="actions">
          <Link className="button" href={`/register?invite=${invite.token}`}>
            Create account
          </Link>
          <Link href={`/login?invite=${invite.token}`}>I have an account</Link>
        </div>
      )}
      {user && user.email === invite.email && (
        <button onClick={() => router.post(`/invite/${invite.token}`)}>
          Accept invitation
        </button>
      )}
      {user && user.email !== invite.email && (
        <>
          <p>
            You are signed in as {user.email}. Sign out, then open this link again.
          </p>
          <button className="secondary" onClick={() => router.post("/logout")}>
            Sign out
          </button>
        </>
      )}
    </AuthLayout>
  );
}
