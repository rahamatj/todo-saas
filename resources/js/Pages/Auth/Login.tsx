import type { FormEvent } from "react";
import { Link, useForm } from "@inertiajs/react";
import AuthLayout from "../../components/AuthLayout";
import { Field } from "../../components/ui";
import type { Invite } from "../../types";

export default function Login({ invite }: { invite: Invite }) {
  const form = useForm({
    email: invite?.email ?? "",
    password: "",
    invite: invite?.token ?? "",
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    form.post("/login", { onError: () => form.reset("password") });
  }

  return (
    <AuthLayout
      title="Sign in"
      intro={invite ? `Sign in to join ${invite.workspace}.` : undefined}
    >
      <form className="stack" onSubmit={submit}>
        <Field label="Email" error={form.errors.email}>
          <input
            type="email"
            required
            autoComplete="email"
            value={form.data.email}
            onChange={(event) => form.setData("email", event.target.value)}
          />
        </Field>
        <Field label="Password" error={form.errors.password}>
          <input
            type="password"
            required
            autoComplete="current-password"
            value={form.data.password}
            onChange={(event) => form.setData("password", event.target.value)}
          />
        </Field>
        <button type="submit" disabled={form.processing}>
          Sign in
        </button>
      </form>
      <p className="muted">
        New here?{" "}
        <Link href={invite ? `/register?invite=${invite.token}` : "/register"}>
          Create an account
        </Link>
      </p>
    </AuthLayout>
  );
}
