import { cloneElement, useId, type ReactElement, type ReactNode } from "react";
import { usePage } from "@inertiajs/react";
import type { SharedProps } from "../types";

export function useShared() {
  return usePage<SharedProps>().props;
}

/** Labels a single control and ties its error message to it. */
export function Field({
  label,
  error,
  children,
}: {
  label: string;
  error?: string;
  children: ReactElement<Record<string, unknown>>;
}) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {cloneElement(children, {
        id,
        "aria-invalid": Boolean(error),
        "aria-describedby": error ? `${id}-error` : undefined,
      })}
      {error && (
        <small id={`${id}-error`} role="alert">
          {error}
        </small>
      )}
    </div>
  );
}

export function Flash() {
  const { flash } = useShared();
  return (
    <div aria-live="polite">
      {flash.error && <p className="notice notice-error">{flash.error}</p>}
      {flash.message && (
        <div className="notice">
          <span>{flash.message}</span>
          {flash.link && (
            <input
              readOnly
              aria-label="Invitation link"
              value={flash.link}
              onFocus={(event) => event.target.select()}
            />
          )}
        </div>
      )}
    </div>
  );
}

export function PageHeader({
  eyebrow,
  title,
  children,
}: {
  eyebrow: string;
  title: string;
  children?: ReactNode;
}) {
  return (
    <header className="page-header">
      <div>
        <p className="eyebrow">{eyebrow}</p>
        <h1>{title}</h1>
      </div>
      {children}
    </header>
  );
}
