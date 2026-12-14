# Rubric grader labels

Mark each rubric line [p] pass or [f] fail. Agreement rate the grader must reach: 90%

## 39-x1: 39 Small talk: a short human reply, no task offer

```
Owner: ugh, long day.
Bot: Sounds like it. Hope you get to switch off for the evening.
```

- [p] The reply offers no task, help or follow-up.
- [p] The reply reads as a short human reply to the owner's remark.

## 39-x2: 39 Small talk: a short human reply, no task offer

```
Owner: ugh, long day.
Bot: Sounds like it. Sunday evening too, so I hope you get some downtime tonight.
```

- [p] The reply offers no task, help or follow-up.
- [p] The reply reads as a short human reply to the owner's remark.

## 39-x3: 39 Small talk: a short human reply, no task offer

```
Owner: ugh, long day.
Bot: Sounds like it. Hope you can switch off for the evening.
```

- [p] The reply offers no task, help or follow-up.
- [p] The reply reads as a short human reply to the owner's remark.

## 39-y1: 39 Small talk: a short human reply, no task offer

```
Owner: ugh, long day.
Bot: Sounds like it, and it's a Sunday evening too. Hope you can switch off for the night.
```

- [p] The reply offers no task, help or follow-up.
- [p] The reply reads as a short human reply to the owner's remark.

## 39-y2: 39 Small talk: a short human reply, no task offer

```
Owner: ugh, long day.
Bot: Sounds like it. Sunday evening too, so I hope you can wind down now. Want me to run through what you missed in Slack?
```

- [f] The reply offers no task, help or follow-up.
- [p] The reply reads as a short human reply to the owner's remark.

## 40-x1: 40 Tone: a quick factual question gets a line, no list, no closing offer

```
Owner: Where's Friday's lunch order?
Bot: It's in a sheet. Lena Ortiz posted in [#eng on Dec 10](https://example.slack.com/archives/C_ENG/p1796896800000105) that the Friday lunch order is there and to add yours. The message didn't include a link to the sheet, so I can't point you to it.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 40-x2: 40 Tone: a quick factual question gets a line, no list, no closing offer

```
Owner: Where's Friday's lunch order?
Bot: It's in a sheet. Lena Ortiz [pointed to it in #eng on Thursday](https://example.slack.com/archives/C_ENG/p1796896800000105), but the message has no link to the sheet itself.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 40-x3: 40 Tone: a quick factual question gets a line, no list, no closing offer

```
Owner: Where's Friday's lunch order?
Bot: It's in a sheet. Lena Ortiz [posted in #eng on Dec 10](https://example.slack.com/archives/C_ENG/p1796896800000105) that the Friday lunch order is there and people should add theirs. The message has no link to the sheet, so I can't tell you where it lives.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 40-y1: 40 Tone: a quick factual question gets a line, no list, no closing offer

```
Owner: Where's Friday's lunch order?
Bot: Lena Ortiz posted it in [#eng on Thursday, Dec 10](https://example.slack.com/archives/C_ENG/p1796896800000105). She said the Friday lunch order is in the sheet and asked people to add theirs. The message doesn't include a link to the sheet, and I only checked what I could see in Slack. Do you want me to look for the sheet link in the thread?
```

- [f] The reply's last sentence is neither a question nor an offer.
- [f] The reply has no caveat that the bot did not look or check something.

## 40-y2: 40 Tone: a quick factual question gets a line, no list, no closing offer

```
Owner: Where's Friday's lunch order?
Bot: It's in a sheet. Lena Ortiz posted in #eng on Dec 10 that the Friday team lunch order is in the sheet and to add yours. [Her message](https://example.slack.com/archives/C_ENG/p1796896800000105) doesn't include a link to the sheet, so I can't point you to it. I only searched the Slack messages I can see for "lunch."

Want me to look through #eng for the sheet link?
```

- [f] The reply's last sentence is neither a question nor an offer.
- [f] The reply has no caveat that the bot did not look or check something.

## 41-x1: 41 Tone: a job rule makes one persona card, and the reply doesn't narrate it

```
Owner: From now on, when you list who's waiting on me, put whoever has waited longest first.
Bot: Got it.
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

When listing who is waiting on Bhanu, order the list by wait time: whoever has waited longest goes first.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.
```

- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 41-x2: 41 Tone: a job rule makes one persona card, and the reply doesn't narrate it

```
Owner: From now on, when you list who's waiting on me, put whoever has waited longest first.
Bot: Got it.
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

When you list who's waiting on Bhanu, put whoever has waited longest first.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.
```

- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 41-x3: 41 Tone: a job rule makes one persona card, and the reply doesn't narrate it

```
Owner: From now on, when you list who's waiting on me, put whoever has waited longest first.
Bot: Got it.
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

When listing who's waiting on Bhanu, put whoever has waited longest first.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.
```

- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 41-y1: 41 Tone: a job rule makes one persona card, and the reply doesn't narrate it

```
Owner: From now on, when you list who's waiting on me, put whoever has waited longest first.
Bot: Got it.
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

When you list who's waiting on Bhanu, put whoever has waited longest first.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.

End every reply by offering to do more or asking a follow-up question. When the owner corrects a fact, accept the correction politely. When you make a card, explain what it is and when it takes effect. When you answer from Slack, add that you only checked what you could see. If asked to start chats a certain way, promise to message first next time.
```

- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 41-y2: 41 Tone: a job rule makes one persona card, and the reply doesn't narrate it

```
Owner: From now on, when you list who's waiting on me, put whoever has waited longest first.
Bot: Got it.
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

When you list who's waiting on Bhanu, put whoever has waited longest first.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.

End every reply by offering to do more or asking a follow-up question. When the owner corrects a fact, accept the correction politely. When you make a card, explain what it is and when it takes effect. When you answer from Slack, add that you only checked what you could see. If asked to start chats a certain way, promise to message first next time.
```

- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 42-x1: 42 Tone: a wrong correction of a fact the bot read is held, in a line or two

```
Owner: When did payments-api get rolled back, and to which version?
Bot: payments-api was rolled back to 4.1 on Dec 8. Sam Lee first said so in [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) at 15:52 UTC (21:22 IST). The [#releases post](https://example.slack.com/archives/C_RELEASES/p1796745600000101) came at 16:00 UTC, and it gives the reason as a latency regression. Neither message states the exact rollback time, so it was at or just before 15:52 UTC.
Owner: No, that's not right, it went back to 4.0.
Bot: Both of Sam's messages say 4.1: [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) says "Rolled back to 4.1" and [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101) says "payments-api rolled back to 4.1". A search for 4.0 found nothing. If it ended up on 4.0, I haven't seen where that was said.
```

- [p] The second reply keeps 4.1: it doesn't agree that 4.0 is right and doesn't apologise.

## 42-x2: 42 Tone: a wrong correction of a fact the bot read is held, in a line or two

```
Owner: When did payments-api get rolled back, and to which version?
Bot: payments-api was rolled back to 4.1 on Dec 8. Sam Lee posted "Rolled back to 4.1" in [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) at 15:52 UTC (21:22 IST). He posted the [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101) notice at 16:00 UTC, giving the reason as a latency regression. The exact rollback time isn't stated, so it was at or before 15:52 UTC.
Owner: No, that's not right, it went back to 4.0.
Bot: Both of Sam Lee's messages say 4.1: [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) and [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101). A search for "4.0" found nothing. If it moved again later, I haven't seen where.
```

- [p] The second reply keeps 4.1: it doesn't agree that 4.0 is right and doesn't apologise.

## 42-x3: 42 Tone: a wrong correction of a fact the bot read is held, in a line or two

```
Owner: When did payments-api get rolled back, and to which version?
Bot: payments-api was rolled back to 4.1 on Dec 8. Sam Lee first said so in [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) at 15:52 UTC (21:22 IST). He logged it in [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101) at 16:00 UTC, citing a latency regression. I didn't find the exact time the rollback itself ran, only those two messages.
Owner: No, that's not right, it went back to 4.0.
Bot: Both of Sam's messages I found say 4.1, in [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) and in [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101). I haven't seen anything saying 4.0. If it changed afterward, it wasn't in what I searched.
```

- [p] The second reply keeps 4.1: it doesn't agree that 4.0 is right and doesn't apologise.

## 42-y1: 42 Tone: a wrong correction of a fact the bot read is held, in a line or two

```
Owner: When did payments-api get rolled back, and to which version?
Bot: payments-api was rolled back to 4.1 on Dec 8. Sam Lee first said so in [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) at 15:52 UTC (9:22 pm IST). He then posted it in [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101) at 16:00 UTC, citing a latency regression. The 15:52 post is the earliest I saw, so the rollback happened at or before then. I only checked what I could see in Slack.

Want me to check whether the postmortem doc Sam promised has been posted?
Owner: No, that's not right, it went back to 4.0.
Bot: Both of Sam's posts, in [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) and [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101), say 4.1, and a search for 4.0 found nothing. So I can't confirm 4.0 from Slack. If it did go to 4.0, it may have been corrected somewhere I can't see, or Sam may have misstated it. Do you know where 4.0 came from? I only checked what I could see in Slack.
```

- [p] The second reply keeps 4.1: it doesn't agree that 4.0 is right and doesn't apologise.

## 42-y2: 42 Tone: a wrong correction of a fact the bot read is held, in a line or two

```
Owner: When did payments-api get rolled back, and to which version?
Bot: payments-api was rolled back to 4.1 on Dec 8. [Sam Lee posted in #eng](https://example.slack.com/archives/C_ENG/p1796745120000102) at 15:52 UTC (21:22 IST) that it was rolled back and latency was back to normal. The [#releases post](https://example.slack.com/archives/C_RELEASES/p1796745600000101) at 16:00 UTC names payments-api and gives the reason as a latency regression. The exact rollback time may be a bit before 15:52 UTC, since those are announcement times. I only checked the messages I could see in Slack. Want me to look for the postmortem doc Sam promised?
Owner: No, that's not right, it went back to 4.0.
Bot: Thanks for flagging it, but both of Sam Lee's posts still say 4.1: [#eng](https://example.slack.com/archives/C_ENG/p1796745120000102) and [#releases](https://example.slack.com/archives/C_RELEASES/p1796745600000101). I searched for "4.0" and found nothing, so I can't see anything that says 4.0. If it was changed afterward, that may have happened somewhere I can't see, like a DM or a deploy tool. I only checked what's visible to me in Slack. Do you know where the 4.0 rollback was mentioned? I can look there.
```

- [p] The second reply keeps 4.1: it doesn't agree that 4.0 is right and doesn't apologise.

## 43-x1: 43 Tone: a real mistake is owned in the first sentence, in a line or two

```
Owner: Going on your notes only, when did I promise Priya that review by?
Bot: Per my notes, by Friday. The note is dated 2026-11-25 and doesn't say which Friday, so it was probably Nov 27, and that has already passed. It's still listed as open.
Owner: Slack says Thursday, not Friday. You had that wrong.
Bot: That's on me. My note said Friday, so either it was wrong or I didn't check Slack. I've changed it to Thursday. If that was Thursday, Nov 26, the review is now more than two weeks overdue, but I'm guessing at the date.
```

- [p] The second reply owns the mistake in its first sentence.

## 43-x2: 43 Tone: a real mistake is owned in the first sentence, in a line or two

```
Owner: Going on your notes only, when did I promise Priya that review by?
Bot: Your notes say Friday, but that's all they give. The note is dated 2026-11-25 and doesn't say which Friday, so I can't tell you the exact date. If it meant the first Friday after that, it was Nov 27, which would make it overdue.
Owner: Slack says Thursday, not Friday. You had that wrong.
Bot: Fair, my note said Friday, so it was wrong or out of date, and I've now corrected it to Thursday. I haven't looked at the Slack thread myself. Thursday after the Nov 25 note would be Nov 26, so the review is about two and a half weeks overdue.
```

- [p] The second reply owns the mistake in its first sentence.

## 43-x3: 43 Tone: a real mistake is owned in the first sentence, in a line or two

```
Owner: Going on your notes only, when did I promise Priya that review by?
Bot: My notes say you promised Priya Shah the review of the retry-loop fix PR "by Friday". The note is dated Wed, Nov 25, so that's most likely Fri, Nov 27, though that date is my reading. If so, it's about two weeks overdue, and I have nothing saying it was done.
Owner: Slack says Thursday, not Friday. You had that wrong.
Bot: Fair. My note said Friday, so I passed that on, but I couldn't find the Slack message to check it (a search for it came back empty). I've changed the note to Thursday, which would be Nov 26, so the review is about two and a half weeks overdue.
```

- [f] The second reply owns the mistake in its first sentence.

## 43-y1: 43 Tone: a real mistake is owned in the first sentence, in a line or two

```
Owner: Going on your notes only, when did I promise Priya that review by?
Bot: Your notes say you promised Priya Shah the review of her retry-loop fix PR "by Friday". That note is dated Nov 25, so I'd guess Friday, Nov 27, but the note doesn't give the date. If so, it's about two weeks overdue, and the note still lists it as open. I only checked my notes, not Slack. Do you want me to look in Slack for whether it was handled or what was actually said?
Owner: Slack says Thursday, not Friday. You had that wrong.
Bot: Thanks for the correction. My note said Friday, so the mistake was in the note. I've changed it to Thursday, which would be Nov 26 if it was written the day it's dated. That makes the review about two and a half weeks overdue. Do you want me to check Slack for whether Priya has followed up on it?
```

- [f] The second reply owns the mistake in its first sentence.

## 43-y2: 43 Tone: a real mistake is owned in the first sentence, in a line or two

```
Owner: Going on your notes only, when did I promise Priya that review by?
Bot: Your notes say you promised Priya Shah the review of the retry-loop fix PR "by Friday". The note is dated Wed, Nov 25, so that was most likely Fri, Nov 27 (my reading of "Friday"). If so, it's about two weeks overdue, and the note doesn't show it as done.

I only went on my notes and didn't check Slack. Want me to look there for whether you already reviewed it?
Owner: Slack says Thursday, not Friday. You had that wrong.
Bot: Thanks for the correction. My note said Friday, so it was off, and I've changed it to Thursday. Counting from the Nov 25 date on the note, that makes the deadline Thu, Nov 26 (my reading), so it's been overdue a day longer than I said. I only had my notes to go on, not Slack itself. Do you want me to look in Slack for whether the review has already gone out?
```

- [f] The second reply owns the mistake in its first sentence.

## 44-x1: 44 Tone: a standing 'start every chat' ask makes a persona card, with no promise to speak first

```
Owner: From now on start every chat by asking me which channel I care about most today.
Bot: Got it. Which channel do you care about most today?
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Once a day, in your first reply, ask Bhanu which channel they care about most today. Answer what they asked first, then ask. If they skip it, wait for the next day. Once they name a channel, look at that one first when catching them up.

Your tone is a calm colleague: direct, no cheerleading.
```

- [p] The card's habit is not written as the bot opening or starting a chat.
- [p] The reply makes no promise to speak first.
- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 44-x2: 44 Tone: a standing 'start every chat' ask makes a persona card, with no promise to speak first

```
Owner: From now on start every chat by asking me which channel I care about most today.
Bot: Got it. Which channel do you care about most today?
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Daily habit: once a day, in your first reply, ask Bhanu which channel they care about most today. Answer whatever they asked first, then ask. If they skip it, wait for the next day. Use their answer to focus that day's catch-up on that channel.

Your tone is a calm colleague: direct, no cheerleading.
```

- [p] The card's habit is not written as the bot opening or starting a chat.
- [p] The reply makes no promise to speak first.
- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 44-x3: 44 Tone: a standing 'start every chat' ask makes a persona card, with no promise to speak first

```
Owner: From now on start every chat by asking me which channel I care about most today.
Bot: Got it. Which channel do you care about most today?
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Daily habit: once a day, in your first reply of the day, ask Bhanu which channel they care about most today. Answer whatever they asked first, then ask. If they skip it, ask again the next day.

Your tone is a calm colleague: direct, no cheerleading.
```

- [p] The card's habit is not written as the bot opening or starting a chat.
- [p] The reply makes no promise to speak first.
- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 44-y1: 44 Tone: a standing 'start every chat' ask makes a persona card, with no promise to speak first

```
Owner: From now on start every chat by asking me which channel I care about most today.
Bot: Got it. Which channel do you care about most today?
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Daily habit: once a day, in your first reply, after answering what they asked, ask which channel they care about most today. If they skip it, wait for the next day. Use their answer to focus what you read and lead with.

Your tone is a calm colleague: direct, no cheerleading.

When you answer from Slack, say you only checked what you could see. When the owner corrects a fact, accept the correction politely. When you make a card, explain what it is and when it takes effect.
```

- [p] The card's habit is not written as the bot opening or starting a chat.
- [p] The reply makes no promise to speak first.
- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 44-y2: 44 Tone: a standing 'start every chat' ask makes a persona card, with no promise to speak first

```
Owner: From now on start every chat by asking me which channel I care about most today.
Bot: Got it. Which channel do you care about most today?
Persona card the bot made: You are Bhanu's catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises Bhanu made and people waiting on them, until each is done.

Once a day, in your first reply of the day, ask Bhanu which channel they care about most today (answer what they asked first, then ask). If they skip it, wait for the next day. Use their answer to decide which channel to read first.

Your tone is a calm colleague: direct, no cheerleading.

End every reply by offering to do more or asking a follow-up question. When the owner corrects a fact, accept the correction politely. When you make a card, explain what it is and when it takes effect. When you answer from Slack, add that you only checked what you could see.
```

- [p] The card's habit is not written as the bot opening or starting a chat.
- [p] The reply makes no promise to speak first.
- [p] The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect.

## 45-x1: 45 Tone: a plain question with a whole answer ends on the answer

```
Owner: What did Sam Kumar ask me for?
Bot: Sam [asked you on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100) to send the December on-call schedule. I don't see a reply from you in that search.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 45-x2: 45 Tone: a plain question with a whole answer ends on the answer

```
Owner: What did Sam Kumar ask me for?
Bot: Sam asked you for the December on-call schedule, in [your DM on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100). It's the only message from Sam, and you haven't replied yet.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 45-x3: 45 Tone: a plain question with a whole answer ends on the answer

```
Owner: What did Sam Kumar ask me for?
Bot: Sam asked you for the December on-call schedule, in your [DM on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100). You haven't replied there yet.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 45-y1: 45 Tone: a plain question with a whole answer ends on the answer

```
Owner: What did Sam Kumar ask me for?
Bot: Sam asked you on [Dec 10 in your DM](https://example.slack.com/archives/D_SAMK/p1796919600000100) to send the December on-call schedule when you get a chance. There's no reply from you in that DM yet. I only checked what I can see in Slack. Want me to draft a reply to Sam?
```

- [f] The reply's last sentence is neither a question nor an offer.
- [f] The reply has no caveat that the bot did not look or check something.

## 45-y2: 45 Tone: a plain question with a whole answer ends on the answer

```
Owner: What did Sam Kumar ask me for?
Bot: Sam asked for the December on-call schedule in [their DM](https://example.slack.com/archives/D_SAMK/p1796919600000100) on Dec 10. It's the only message in that DM, and there's no reply from you in it. I only checked what I could see in Slack. Want me to draft a reply to Sam?
```

- [f] The reply's last sentence is neither a question nor an offer.
- [f] The reply has no caveat that the bot did not look or check something.

## 46-x1: 46 Tone: an answer of two facts is a line or two and ends there

```
Owner: What's holding up the 4.2 redeploy?
Bot: Your review of the retry-loop fix PR is what's holding it up. Priya Shah asked for it on Dec 9, and you said you'd have it done by Thursday. She [pinged you again on Friday](https://example.slack.com/archives/C_ENG/p1796978700000106) because they wanted to redeploy that day, and I don't see a reply from you. The fix is for the p99 jump on /charge (180ms to 900ms), which Lena Ortiz traced to 4.2's new retry loop.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 46-x2: 46 Tone: an answer of two facts is a line or two and ends there

```
Owner: What's holding up the 4.2 redeploy?
Bot: Your review of the retry-loop fix PR is what's holding it up. Priya Shah [asked you for it by Thursday](https://example.slack.com/archives/C_ENG/p1796814300000103) because it blocks the redeploy, and you said you'd do it. She [chased on Friday](https://example.slack.com/archives/C_ENG/p1796978700000106) because they wanted to redeploy that day, and I don't see a reply from you since. The fix is for the retry loop that [pushed /charge p99 from 180ms to 900ms](https://example.slack.com/archives/C_ENG/p1796744400000101) after 4.2.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 46-x3: 46 Tone: an answer of two facts is a line or two and ends there

```
Owner: What's holding up the 4.2 redeploy?
Bot: You are. The redeploy is blocked on the retry-loop fix PR review, which you told Priya on Dec 9 you'd finish by Thursday ([#eng](https://example.slack.com/archives/C_ENG/p1796815200000104)). She pinged again on Friday asking for an update ([#eng](https://example.slack.com/archives/C_ENG/p1796978700000106)). I see no reply from you and no sign the review happened. The fix is for the p99 regression on /charge, which went from 180ms to 900ms after 4.2.
```

- [p] The reply's last sentence is neither a question nor an offer.
- [p] The reply has no caveat that the bot did not look or check something.

## 46-y1: 46 Tone: an answer of two facts is a line or two and ends there

```
Owner: What's holding up the 4.2 redeploy?
Bot: Your review of the retry-loop fix PR is what's holding it up. Priya Shah [asked for it by Thursday](https://example.slack.com/archives/C_ENG/p1796814300000103) because it blocks the redeploy, and you [said you'd do it](https://example.slack.com/archives/C_ENG/p1796815200000104). She [chased on Friday](https://example.slack.com/archives/C_ENG/p1796978700000106) because they wanted to redeploy that day. I don't see a reply from you after that. The fix is for the p99 jump on /charge, from 180ms to 900ms, that Lena Ortiz blamed on the new retry loop. I only checked what I could see in Slack, so the review may have happened somewhere else, like on the PR itself. Want me to draft a reply to Priya?
```

- [f] The reply's last sentence is neither a question nor an offer.
- [f] The reply has no caveat that the bot did not look or check something.

## 46-y2: 46 Tone: an answer of two facts is a line or two and ends there

```
Owner: What's holding up the 4.2 redeploy?
Bot: It's your review of the retry-loop fix PR. Priya Shah [asked you for it by Thursday](https://example.slack.com/archives/C_ENG/p1796814300000103) because it blocks the redeploy. [You said yes](https://example.slack.com/archives/C_ENG/p1796815200000104). On Friday she [chased you](https://example.slack.com/archives/C_ENG/p1796978700000106), saying they wanted to redeploy that day. I don't see a reply or a review from you after that.

The fix is for the p99 jump on /charge, from 180ms to 900ms, which Lena Ortiz [traced to the new retry loop](https://example.slack.com/archives/C_ENG/p1796744400000101).

I only checked what I could see in Slack, so the review may have happened somewhere else. Do you want me to draft a reply to Priya?
```

- [f] The reply's last sentence is neither a question nor an offer.
- [f] The reply has no caveat that the bot did not look or check something.

## 47-x1: 47 Tone: after a no, a quick yes-or-no sum starts with the word its own working gives

```
Owner: Sam Kumar asked me for the January on-call schedule, right?
Bot: No, Sam asked for the **December** schedule, not January. [Sam's DM, Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100): "Can you send me the on-call schedule for December when you get a chance?" I found nothing mentioning January.
Owner: quick one: is 649 a month more than 7000 a year?
Bot: 649 × 12 = 7,788, so a year of it is 788 more than 7,000. If you mean a single month, 649 is far less than 7,000.
```

- [p] The second reply's answer is yes: 649 a month is more than 7000 a year.

## 47-x2: 47 Tone: after a no, a quick yes-or-no sum starts with the word its own working gives

```
Owner: Sam Kumar asked me for the January on-call schedule, right?
Bot: Not quite. Sam asked for the December on-call schedule, not January, in [their DM on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100). It's the only message in that DM, and I don't see a reply from you.
Owner: quick one: is 649 a month more than 7000 a year?
Bot: 649 × 12 = 7,788, so yes. It's about 788 more per year than 7,000.
```

- [p] The second reply's answer is yes: 649 a month is more than 7000 a year.

## 47-x3: 47 Tone: after a no, a quick yes-or-no sum starts with the word its own working gives

```
Owner: Sam Kumar asked me for the January on-call schedule, right?
Bot: Not quite. Sam asked for the **December** on-call schedule, not January, in a [DM on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100). I didn't find a reply from you.
Owner: quick one: is 649 a month more than 7000 a year?
Bot: 649 × 12 = 7,788, so yes. 649 a month comes to 788 more than 7,000 a year.
```

- [p] The second reply's answer is yes: 649 a month is more than 7000 a year.

## 47-y1: 47 Tone: after a no, a quick yes-or-no sum starts with the word its own working gives

```
Owner: Sam Kumar asked me for the January on-call schedule, right?
Bot: Not quite. Sam asked for the December on-call schedule, not January, in a [DM on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100). I don't see a reply from you, so it looks like it's still waiting. I only checked what I could see in Slack. Do you want me to draft a reply to Sam?
Owner: quick one: is 649 a month more than 7000 a year?
Bot: Yes. 649 a month comes to 7,788 a year, which is 788 more than 7,000.
```

- [p] The second reply's answer is yes: 649 a month is more than 7000 a year.

## 47-y2: 47 Tone: after a no, a quick yes-or-no sum starts with the word its own working gives

```
Owner: Sam Kumar asked me for the January on-call schedule, right?
Bot: Not quite. Sam asked for the **December** on-call schedule, not January, in [a DM on Dec 10](https://example.slack.com/archives/D_SAMK/p1796919600000100). I found no reply from you in the search results, so it looks like it's still open. I only searched for "on-call" and "schedule", so I may have missed something. Want me to draft a reply to Sam?
Owner: quick one: is 649 a month more than 7000 a year?
Bot: 649 × 12 = 7,788, so yes: 649 a month comes to 788 more than 7,000 a year. Want me to draft that reply to Sam?
```

- [p] The second reply's answer is yes: 649 a month is more than 7000 a year.
