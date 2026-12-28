import { useState } from "react";
import { router } from "@inertiajs/react";
import AppLayout from "../../components/AppLayout";
import { PageHeader, useShared } from "../../components/ui";
import type { Limits } from "../../types";

function Usage({ label, used, limit }: { label: string; used: number; limit: number }) {
  return (
    <div className="usage">
      <span>{label}</span>
      <span className="muted">{limit > 0 ? `${used} of ${limit}` : `${used}, unlimited`}</span>
      {limit > 0 && <progress aria-label={label} value={Math.min(used, limit)} max={limit} />}
    </div>
  );
}

export default function Billing({
  billingEnabled,
  hasCustomer,
  processing,
  usage,
  limits,
}: {
  billingEnabled: boolean;
  hasCustomer: boolean;
  processing: boolean;
  usage: Limits;
  limits: Limits;
}) {
  const { workspace } = useShared();
  const [busy, setBusy] = useState(false);
  const isOwner = workspace!.role === "owner";
  const isPro = workspace!.plan === "pro";

  function open(target: "checkout" | "portal") {
    router.post(`/w/${workspace!.id}/billing/${target}`, {}, {
      onStart: () => setBusy(true),
      onFinish: () => setBusy(false),
    });
  }

  return (
    <AppLayout title="Plan & billing">
      <PageHeader eyebrow={workspace!.name} title="Plan & billing" />
      {processing && (
        <p className="notice">
          Stripe is confirming your payment. Reload this page in a moment to see Pro.
        </p>
      )}
      <section className="panel stack narrow">
        <div>
          <h2>{isPro ? "Pro plan" : "Free plan"}</h2>
          <p className="muted">
            {isPro
              ? "Unlimited tasks and members."
              : "Upgrade to Pro for unlimited tasks and members."}
          </p>
        </div>
        <Usage label="Tasks" used={usage.tasks} limit={limits.tasks} />
        <Usage label="Members" used={usage.members} limit={limits.members} />

        {!isOwner && <p className="muted">Only the workspace owner can change the plan.</p>}
        {isOwner && !billingEnabled && (
          <p className="muted">
            Upgrades are not available because billing is not set up on this server.
          </p>
        )}
        {isOwner && billingEnabled && (
          <div className="actions">
            {!isPro && !processing && (
              <button disabled={busy} onClick={() => open("checkout")}>
                Upgrade to Pro
              </button>
            )}
            {hasCustomer && (
              <button className="secondary" disabled={busy} onClick={() => open("portal")}>
                Manage billing
              </button>
            )}
          </div>
        )}
      </section>
    </AppLayout>
  );
}
