import type { ReactNode } from "react";
import { Disclosure } from "@heroui/react";

type Props = { title: string; testId: string; open?: boolean; children: ReactNode };

/** What not everyone needs, folded under a title. `open` is how it starts. */
export function More({ title, testId, open, children }: Props) {
  return (
    <Disclosure defaultExpanded={open}>
      <Disclosure.Heading>
        <Disclosure.Trigger className="flex items-center gap-2 text-left text-sm font-medium" data-testid={testId}>{title} <Disclosure.Indicator /></Disclosure.Trigger>
      </Disclosure.Heading>
      <Disclosure.Content><Disclosure.Body className="flex flex-col gap-3 pt-3">{children}</Disclosure.Body></Disclosure.Content>
    </Disclosure>
  );
}
