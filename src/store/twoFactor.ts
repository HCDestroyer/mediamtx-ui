import { promptQueue } from "./promptQueue";

const queue = promptQueue();

export const useTwoFactor = queue.usePrompt;

/** Asks the person for the verification code of a login; null when they cancel. */
export const requestTwoFactorCode = queue.ask;
