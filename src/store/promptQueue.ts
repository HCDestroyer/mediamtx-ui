import { create } from "zustand";

export interface Prompt {
  id: number;
  /** The previous answer was wrong. */
  retry: boolean;
  resolve: (answer: string | null) => void;
}

/**
 * A question the panel asks in a dialog from code that is not a component. `ask` resolves with the answer, or null
 * when the person cancels. Requests queue up, so two servers asking at once get one dialog each, in turn.
 */
export function promptQueue() {
  const usePrompt = create<{ prompt: Prompt | null }>()(() => ({ prompt: null }));
  let waiting: Promise<unknown> = Promise.resolve();
  let counter = 0;

  function ask(retry: boolean): Promise<string | null> {
    const run = () =>
      new Promise<string | null>((resolve) => {
        const id = ++counter;
        let done = false;
        usePrompt.setState({
          prompt: {
            id,
            retry,
            // Answering twice (submit, then the dialog unmounting) must not clear a later prompt.
            resolve: (answer) => {
              if (done) return;
              done = true;
              if (usePrompt.getState().prompt?.id === id) usePrompt.setState({ prompt: null });
              resolve(answer);
            },
          },
        });
      });
    const result = waiting.then(run, run);
    waiting = result.catch(() => undefined);
    return result;
  }

  return { usePrompt, ask };
}
