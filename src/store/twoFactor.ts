import { create } from "zustand";

interface Prompt {
  id: number;
  retry: boolean;
  resolve: (code: string | null) => void;
}

interface TwoFactorState {
  prompt: Prompt | null;
}

export const useTwoFactor = create<TwoFactorState>()(() => ({ prompt: null }));

let waiting: Promise<unknown> = Promise.resolve();
let counter = 0;

/**
 * Asks the person for the verification code (the panel shows a dialog) and resolves with it, or null when they
 * cancel. Requests queue up, so two servers asking at once get one dialog each, in turn.
 */
export function requestTwoFactorCode(retry: boolean): Promise<string | null> {
  const run = () =>
    new Promise<string | null>((resolve) => {
      const id = ++counter;
      let done = false;
      useTwoFactor.setState({
        prompt: {
          id,
          retry,
          // Answering twice (submit, then the dialog unmounting) must not clear a later prompt.
          resolve: (code) => {
            if (done) return;
            done = true;
            if (useTwoFactor.getState().prompt?.id === id) useTwoFactor.setState({ prompt: null });
            resolve(code);
          },
        },
      });
    });
  const result = waiting.then(run, run);
  waiting = result.catch(() => undefined);
  return result;
}
