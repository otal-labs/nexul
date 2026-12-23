// What a half-typed doc comment is kept under in the chat drafts, beside each conversation's.
export const quoteDraftKey = (docId: string) => `doc-quote:${docId}`;
export const commentDraftKey = (docId: string) => `doc-comment:${docId}`;
export const replyDraftKey = (commentId: string) => `doc-reply:${commentId}`;
