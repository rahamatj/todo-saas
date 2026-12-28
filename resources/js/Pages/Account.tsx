import type { FormEvent } from "react";
import { useForm } from "@inertiajs/react";
import AppLayout from "../components/AppLayout";
import { Field, PageHeader, useShared } from "../components/ui";

export default function Account() {
  const { user } = useShared();
  const profile = useForm({ name: user!.name });
  const password = useForm({ current: "", password: "" });

  function saveProfile(event: FormEvent) {
    event.preventDefault();
    profile.put("/account");
  }

  function savePassword(event: FormEvent) {
    event.preventDefault();
    password.put("/account/password", { onSuccess: () => password.reset() });
  }

  return (
    <AppLayout title="Your account">
      <PageHeader eyebrow={user!.email} title="Your account" />
      <form className="panel stack narrow" onSubmit={saveProfile}>
        <h2>Profile</h2>
        <Field label="Name" error={profile.errors.name}>
          <input
            required
            maxLength={80}
            autoComplete="name"
            value={profile.data.name}
            onChange={(event) => profile.setData("name", event.target.value)}
          />
        </Field>
        <div className="actions">
          <button type="submit" disabled={profile.processing}>
            Save profile
          </button>
        </div>
      </form>
      <form className="panel stack narrow" onSubmit={savePassword}>
        <h2>Password</h2>
        <Field label="Current password" error={password.errors.current}>
          <input
            type="password"
            required
            autoComplete="current-password"
            value={password.data.current}
            onChange={(event) => password.setData("current", event.target.value)}
          />
        </Field>
        <Field label="New password (8 characters or more)" error={password.errors.password}>
          <input
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
            value={password.data.password}
            onChange={(event) => password.setData("password", event.target.value)}
          />
        </Field>
        <div className="actions">
          <button type="submit" disabled={password.processing}>
            Change password
          </button>
        </div>
      </form>
    </AppLayout>
  );
}
