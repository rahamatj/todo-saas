import { Link } from "@inertiajs/react";
import AuthLayout from "../components/AuthLayout";

export default function NotFound() {
  return (
    <AuthLayout
      title="Page not found"
      intro="It may have been deleted, or you may not have access to it."
    >
      <Link href="/">Go home</Link>
    </AuthLayout>
  );
}
