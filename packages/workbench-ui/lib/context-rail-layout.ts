/** Whether the Work context card lies over the conversation instead of beside
 * it, as in a window at most 900px wide (context-rail.css): a page then starts
 * with the card closed, so it opens on the conversation. */
export const contextCoversConversation = () => window.matchMedia?.("(max-width: 900px)").matches ?? false;
