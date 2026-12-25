# Glossary

Domain language for Budgestify. No implementation details here.

| Term | Definition | Avoid |
|---|---|---|
| **User** | A person who logs in (local account or OIDC). Can belong to several Households. | account |
| **Admin** | A User who manages the server: invites new Users. The first User is admin. | superuser, root |
| **App session** | What a native app keeps after a login on one device: its own token, which the User can end from their sessions without touching the others. A browser has a cookie session instead. | API key, device token |
| **Linked identity** | An identity of the server's OIDC provider that logs in as a User, besides or instead of their password. The User sees and removes theirs. | linked account, SSO account |
| **Invitation** | A single-use, expiring token an Admin gives someone so they can register. | invite code |
| **Household** | A group of Members sharing a budget. A trip with friends is also a Household (a **Trip**). | house, group |
| **Member** | A User within a given Household, or a Guest of a Trip. | participant |
| **Household admin** | A Member who manages a Household: invites Members, manages joint Accounts and the name. Its creator is the first. Not the server Admin. | owner (of a Household) |
| **Household invitation** | An offer from a Household admin to a User to become a Member; the User accepts or declines it. Not an Invitation. | — |
| **Trip** | A Household for a trip with friends: it may have Guests and expenses paid by someone with no Account in it. Fixed when the Household is created. | — |
| **Guest** | A Member of a Trip with a display name and no User account: cannot log in, can pay and share expenses; a Household admin manages them. | — |
| **Owner** | Who a line belongs to: one Member, or the Household ("Shared"). Never partial. | — |
| **Shared** | Owned by the Household rather than a Member. | common |
| **Split rule** | How a Shared expense is divided between Members: equal, income-proportional (by each Member's planned monthly income), fixed shares, exact amounts. One default per Household, overridable on a Shared Recurring charge and on a Shared expense, and it may name only some of the Members. | ratio |
| **Category kind** | Whether a category holds spending (expense) or income. A subcategory has its parent's kind; income never counts as spending. | type |
| **Personal charge** | A line on a joint Account marked as one Member's personal expense: they owe it back to the Shared side. | — |
| **Shared expense** | A Transaction owned by the Household, split between Members by a Split rule. | — |
| **Recurring charge** | A planned movement that repeats (rent, salary, subscription) with a real periodicity. Can be income. Amount fixed or estimated. | recurrence |
| **Due item** | One expected occurrence of a Recurring charge on a date. "Unmet" when no Transaction settles it within its grace period. | — |
| **Grace period** | How many days after its date a Due item may still be settled before it is overdue. | tolerance |
| **Match** | The link saying a Transaction settles a Due item. One Transaction settles at most one Due item. | reconciliation |
| **Transaction** | A real movement on an Account. May settle a Due item. | expense |
| **Monthly-equivalent amount** | A Recurring charge expressed per month (29.95/year → 2.50/month). A charge that ends provisions each Due item evenly over the period leading up to it, never after its last Due item and, unless a **provision start** is set, never before its start, so over its life it adds up exactly to what is paid. | — |
| **Provision start** | An optional date on a finite Recurring charge: its first Due item is provisioned evenly from that date's month to its own, to save up ahead of a one-off. Does not change the cash view. | — |
| **Set aside** | A Recurring charge the owner chose to save up for a little every month (into the joint Account, say): Left to live counts its Monthly-equivalent amount every month instead of the whole of it when it falls due. Off by default. | smoothed |
| **Left to live** | Monthly income (planned, plus received outside the plan) − Recurring charges − real spending outside charges. A charge counts whole in the month it falls due, or for its Monthly-equivalent amount when Set aside. A settled Due item counts for what was really paid, a skipped one for nothing. Per Member and per Household. | remainder |
| **Cash view** | Left to live counting only the Due items that actually fall in the month, Set aside or not. | — |
| **Cashflow** | A month's income, where it goes (spending by category, down the category tree) and what is left over or missing, drawn as a Sankey diagram. Same scope and Spending rule as Left to live; Transfers excluded; income is the positive net of each income category, uncategorised inflows, and what a spending category took in beyond what it spent. | — |
| **Scenario** | A copy of the plan with changed assumptions. Never touches real data. Exactly one is active. | simulation |
| **Baseline** | The starting numbers of a month a Scenario is compared with, per category and income: the real numbers (actuals) for a past or the current month; for a future month the median of each category over the last complete months, or numbers entered by hand. | — |
| **Left over** | In a Scenario comparison, a month's income minus spending (not Left to live: no Monthly-equivalent amounts). | — |
| **Savings** | A month's income minus spending (Transfers excluded), for the Household's Shared lines or for one Member: their share of Shared lines plus, for themselves only, their own private lines. Negative when spending is higher. Not Left to live: no Monthly-equivalent amounts. | — |
| **Savings rate** | Savings divided by income for a month. Empty when income is zero. | — |
| **Planned vs actual** | A month's Due items of Recurring charges and Caps set against the Transactions that happened, per category. | budget vs actual |
| **Reference currency** | The currency a Household aggregates in, and a User their personal budget and Net worth: the one of their profile, else their oldest home's, else that of most of their Accounts. | base currency |
| **Exchange rate** | Units of one currency per unit of another on a date, an exact decimal, from the Bank of Canada (CAD pairs) or the ECB (EUR pairs), or crossed through CAD or EUR. A weekend or holiday takes the latest earlier one. Converts a line into the Reference currency. | fx rate (in UI and docs) |
| **Forced rate** | An exchange rate a Household admin sets by hand for one currency into the Household's Reference currency; it overrides the automatic ones for every date. | manual rate, override |
| **Account** | A bank account, card, savings, loan or investment account, with its own currency. Owned by a User or a Household (joint). | — |
| **Category** | A label classifying Transactions, nested to any depth. Belongs to a Household, or to a User for lines outside any Household. Seeded defaults keep a stable key and are shown in the UI language until a User renames them. | — |
| **Tag** | A free-form label on a Transaction, several per line. | label |
| **History** | The audit trail of an Account or Transaction: who changed it, when, before and after. Kept after a delete. | log |
| **Transfer** | A movement between two Accounts, with two linked legs, or one leg when the other account is not followed. Neither income nor spending. | — |
| **Member balance** | What the Household owes a Member (positive) or a Member owes the Household's other Members (negative), net, in the Reference currency. Comes from Shared expenses a Member paid from their own Account, from Personal charges, from Reimbursements, and from Settlements; Shared lines on joint Accounts and other Transfers create none. | debt |
| **Reimbursement** | A Transfer from a joint Account to a Member's personal Account: the Member takes back what they paid for the Household. Lowers what they are owed, like a Shared expense in reverse. Not in a trip. | refund, withdrawal |
| **Settlement** | A payment that clears a Member balance. Marked paid by the debtor, confirmed by the creditor (or shown by a Transaction on the creditor's Account), or cancelled while only paid. Paid and confirmed ones count; cancelled ones do not. | refund |
| **Categorisation rule** | A condition on a Transaction (description text, Account, sign, amount range) that sets its category when it has none and may settle a Due item of a Recurring charge. Owned by a Household or a User; the first matching rule by priority wins. | auto-category |
| **Transfer detection** | Recognising, when a Connector imports a line, that it is the other leg of a line on another of the User's Accounts, and linking both as a Transfer. | — |
| **Merchant** | The normalised counterparty name of a Transaction, derived from its description (or the connector's merchant name): the same shop gives the same Merchant whatever the bank's wording. | payee, vendor |
| **Bank description** | The bank's own wording of an imported Transaction, kept beside its description as the Connector reports it (it often still carries a note the normalised description lost). Read-only, visible to whoever can see the line, and not hidden by editing the Description. Shown on the Transaction when it differs from the description. | original description, memo |
| **Category source** | Where a Transaction's category came from: User (typed or accepted by a User), Categorisation rule, learned from past Transactions, the Connector, or the Description model. A User's choice is never replaced by an automatic source. | origin |
| **Category suggestion** | A proposed category for a Transaction or a group of them, with its source, a confidence from 0 to 100 and a reason. Not applied until a User accepts it (or a later auto-apply setting allows it). | auto-category |
| **Categorisation run** | One bulk change of categories, recorded so it can be undone as a whole. | batch |
| **Description model** | The small text classifier built into Budgestify that reads a Transaction's description, in any country, and guesses its category. It runs on the server; nothing is sent anywhere. | AI, LLM |
| **Suggested subcategory** | A subcategory Budgestify proposes to create because enough Transactions of a category are of one finer kind ("Cafés" in Restaurants). Created with its Transactions when a User accepts, never proposed again once declined. | — |
| **Automatic sorting** | The pass that recognises Transfers and gives a category to lines without one, new or past. It leaves alone what a User chose or undid. | auto-categorisation |
| **Recurring charge suggestion** | A Recurring charge proposed from past Transactions of the same Merchant that repeat at a regular period; created only when a User accepts it. | detected subscription |
| **Cap** | An optional monthly limit on a category, covering its whole subtree. No rollover. | envelope, budget |
| **Coherence alert** | A warning that the Caps of a category's nearest capped subcategories (no capped category in between) add up to more than its own Cap. Uncapped subcategories are looked through, not counted. | — |
| **Connector** | An automatic source of Transactions: aggregator (Plaid), direct API or file import. | sync, integration |
| **Bank connection** | A User's link to one bank login through an aggregator Connector. Each of its bank accounts is mapped to an Account, or ignored; its Transactions are imported from then on. | item, link |
| **Bank balance** | What the bank says an Account holds (or owes) at a sync, reported by the Connector for the Account's bank account; stored per Account in its own sign (a card's debt is negative). Not a Transaction. Never an investment Account's value. | statement balance, synced balance |
| **Anchoring** | Setting an Account's opening balance so that its balance equals the Bank balance: opening balance = Bank balance minus the sum of its live Transactions (hand-typed ones of the last 2 days are left out: the bank may not have posted them yet). Done automatically once, when a never-anchored Account with a zero opening balance has its provider's history complete and the same figure at two consecutive syncs (never a loan); afterwards only by the explicit "Align with the bank's balance" action. Recorded in the History. | reconciliation, sync balance |
| **Drift** | Account balance minus Bank balance. Zero when the Account agrees with the bank; a short one is only timing between the bank's balance and the posted Transactions. Flagged when non-zero for at least two syncs and a day (never for a loan). | discrepancy, gap |
| **Position** | A holding of one security in an investment Account (quantity, cost basis). | — |
| **Net worth** | Assets + investments − liabilities, tracked over time. | — |
| **Security** | Something that can be held in an investment Account and has a price: a stock, ETF, fund, cryptocurrency or cash. Has a symbol, a name and one currency. Belongs to the User or the Household whose Accounts hold it. | ticker, asset, instrument |
| **Operation** | A dated event on an investment Account: buy, sell, dividend, interest, fee, contribution, withdrawal or split. Positions come from Operations, never the other way round. | trade, order |
| **Reported Operation** | An Operation a Connector told of an Account it feeds. It can only be read and never counts for Positions; it tells what they were in the past. | movement, synced trade |
| **Holdings snapshot** | What a Connector reports an investment Account holds at one moment: each Security with its quantity, its cost and the Connector's price and the date of that price. A new snapshot replaces the previous one. | portfolio sync, holdings import |
| **Positions source** | Where an investment Account's Positions come from: its Operations (default), or its Bank connection's Holdings snapshots ("from the Connector"). Never both: Operations that would change Positions are refused on an Account fed by a Connector. | mode |
| **Cost basis** | What a Position cost to build, fees included, at average cost: a sale removes its share of it proportionally. | book value |
| **Price** | What one unit of a Security was worth on a date, in the Security's currency. A Position is valued at the latest Price on or before the date asked. | quote |
| **Portfolio** | The Positions of an Account, or of all the investment Accounts of a User or a Household, valued in a Reference currency, with unrealised gain and simple return. | holdings |
| **Holding** | One Security seen across the investment Accounts of a scope (an Account, or a Portfolio tree): total quantity, average cost, value, Unrealised gain, last Price, day change, weight, and its Operations. A Position is the part of it in one Account. | — |
| **Average cost** | A Holding's Cost basis divided by its quantity: what one unit cost on average. | book price |
| **Day change** | A Holding's move since the previous Price: quantity × (last Price − previous Price), and that move as a ratio of the previous Price. | daily P&L |
| **Weight** | A Position's or Holding's value as a share of its Account's or of the whole Portfolio's value. | allocation |
| **Period return** | The move of a Security's Price between the first and last day of a chart range, as a ratio of the first Price. Not time-weighted: it ignores quantity changes and dividends. | performance |
| **Price history** | The daily Prices stored for a Security, from the price provider, the Connector's snapshots and Operations, drawn on the Holding's chart. | chart data |
| **Trading currency** | The currency a Security trades in when it is not the one it is held in (a US share a broker reports in CAD). Its Prices stay in the held currency and also carry the **trading price**, the close in the trading currency; the web reads the Security in its trading currency. | quote currency, listing currency |
| **Unrealised gain** | A Position's value minus its Cost basis. Simple return is that gain divided by the Cost basis. | paper profit |
| **Contribution room** | The yearly limit, entered by hand, of what a User may put into a registered Account kind (TFSA, RRSP, FHSA), and what is left once the year's contributions are counted. | allowance |
| **Net worth snapshot** | The Net worth of a User or a Household on a day, kept so its history can be drawn. | — |
| **Notification channel** | An extra place a User receives alerts besides the browser's Web Push: an ntfy topic, a Telegram chat, or the User's native app devices (through the server's Push relay). Each is the User's own and can be turned off. | integration, webhook |
| **Push relay** | A self-hosted service the server Admin configures, that forwards alerts to native apps' devices. | gateway |
