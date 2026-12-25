import { promptQueue } from "./promptQueue";

const queue = promptQueue();

export const useConfirmPassword = queue.usePrompt;

/** Asks the person for their password again before a change that hands over the whole server; null when they cancel. */
export const requestPassword = queue.ask;
