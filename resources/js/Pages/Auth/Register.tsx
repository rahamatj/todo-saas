import type { FormEvent } from "react";
import { Link, useForm } from "@inertiajs/react";
import AuthLayout from "../../components/AuthLayout";
import { Field } from "../../components/ui";
import type { Invite } from "../../types";

export default function Register({ invite }: { invite: Invite }) {
  const form = useForm({
    name: "",
    email: invite?.email ?? "",
    password: "",
    workspace: "",
    invite: invite?.token ?? "",
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    form.post("/register");
  }

  return (
    <AuthLayout
      title="Create your account"
      intro={invite ? `You have been invited to join ${invite.workspace}.` : undefined}
    >
      <form className="stack" onSubmit={submit}>
        <Field label="Your name" error={form.errors.name}>
          <input
            required
            maxLength={80}
            autoComplete="name"
            value={form.data.name}
            onChange={(event) => form.setData("name", event.target.value)}
          />
        </Field>
        <Field label="Email" error={form.errors.email}>
          <input
            type="email"
            required
            readOnly={invite !== null}
            autoComplete="email"
            value={form.data.email}
            onChange={(event) => form.setData("email", event.target.value)}
          />
        </Field>
        <Field label="Password (8 characters or more)" error={form.errors.password}>
          <input
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
            value={form.data.password}
            onChange={(event) => form.setData("password", event.target.value)}
          />
        </Field>
        {!invite && (
          <Field label="Workspace name" error={form.errors.workspace}>
            <input
              required
              maxLength={80}
              placeholder="Your team or company"
              autoComplete="organization"
              value={form.data.workspace}
              onChange={(event) => form.setData("workspace", event.target.value)}
            />
          </Field>
        )}
        <button type="submit" disabled={form.processing}>
          Create account
        </button>
      </form>
      <p className="muted">
        Already have an account?{" "}
        <Link href={invite ? `/login?invite=${invite.token}` : "/login"}>Sign in</Link>
      </p>
    </AuthLayout>
  );
}
