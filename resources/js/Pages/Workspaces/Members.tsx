import type { FormEvent } from "react";
import { router, useForm } from "@inertiajs/react";
import AppLayout from "../../components/AppLayout";
import { Field, PageHeader, useShared } from "../../components/ui";
import type { Invitation, Limits, Member } from "../../types";

export default function Members({
  members,
  invitations,
  limits,
}: {
  members: Member[];
  invitations: Invitation[];
  limits: Limits;
}) {
  const { user, workspace } = useShared();
  const base = `/w/${workspace!.id}`;
  const isOwner = workspace!.role === "owner";
  const canManage = isOwner || workspace!.role === "admin";
  const seats = members.length + invitations.length;
  const form = useForm({ email: "", role: "member" });

  function invite(event: FormEvent) {
    event.preventDefault();
    form.post(`${base}/invitations`, { onSuccess: () => form.reset() });
  }

  function remove(member: Member) {
    const question =
      member.id === user!.id
        ? `Leave ${workspace!.name}?`
        : `Remove ${member.name} from ${workspace!.name}?`;
    if (window.confirm(question)) router.delete(`${base}/members/${member.id}`);
  }

  function canRemove(member: Member) {
    if (member.role === "owner") return false;
    return (
      member.id === user!.id || isOwner || (canManage && member.role === "member")
    );
  }

  return (
    <AppLayout title="Members">
      <PageHeader eyebrow={workspace!.name} title="Members">
        {canManage && limits.members > 0 && (
          <span className="muted">
            {seats} of {limits.members} seats used
          </span>
        )}
      </PageHeader>

      {canManage && (
        <form className="panel stack" onSubmit={invite}>
          <h2>Invite someone</h2>
          <div className="field-grid">
            <Field label="Email" error={form.errors.email}>
              <input
                type="email"
                required
                value={form.data.email}
                onChange={(event) => form.setData("email", event.target.value)}
              />
            </Field>
            <Field label="Role" error={form.errors.role}>
              <select
                value={form.data.role}
                onChange={(event) => form.setData("role", event.target.value)}
              >
                <option value="member">Member</option>
                {isOwner && <option value="admin">Admin</option>}
              </select>
            </Field>
          </div>
          <p className="muted">You will get a link to send them. It lasts 7 days.</p>
          <div className="actions">
            <button type="submit" disabled={form.processing}>
              Create invitation
            </button>
          </div>
        </form>
      )}

      <section className="panel">
        <h2>People</h2>
        <ul className="rows">
          {members.map((member) => (
            <li key={member.id}>
              <div>
                <strong>{member.name}</strong>
                <span className="muted">{member.email}</span>
              </div>
              <div className="actions">
                {isOwner && member.role !== "owner" ? (
                  <select
                    aria-label={`Role of ${member.name}`}
                    value={member.role}
                    onChange={(event) =>
                      router.put(`${base}/members/${member.id}`, {
                        role: event.target.value,
                      })
                    }
                  >
                    <option value="member">Member</option>
                    <option value="admin">Admin</option>
                  </select>
                ) : (
                  <span className="tag">{member.role}</span>
                )}
                {canRemove(member) && (
                  <button className="text danger" onClick={() => remove(member)}>
                    {member.id === user!.id ? "Leave" : "Remove"}
                  </button>
                )}
              </div>
            </li>
          ))}
        </ul>
      </section>

      {invitations.length > 0 && (
        <section className="panel">
          <h2>Pending invitations</h2>
          <ul className="rows">
            {invitations.map((invitation) => (
              <li key={invitation.id}>
                <div>
                  <strong>{invitation.email}</strong>
                  <span className="muted">
                    Expires {new Date(invitation.expiresAt * 1000).toLocaleDateString()}
                  </span>
                </div>
                <div className="actions">
                  <span className="tag">{invitation.role}</span>
                  <button
                    className="text danger"
                    onClick={() => router.delete(`${base}/invitations/${invitation.id}`)}
                  >
                    Revoke
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}
    </AppLayout>
  );
}
