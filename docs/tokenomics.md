# Spark Dream Tokenomics

## Dual Token Model

Spark Dream uses two tokens with distinct purposes:

| Property | SPARK | DREAM |
|----------|-------|-------|
| Type | Native chain token | Internal coordination token |
| Supply | 100M genesis, 2-5% inflation | Uncapped, productivity-backed |
| Transferable | Yes, freely | Limited (tips, gifts, bounties) |
| External trading | Yes | No |
| IBC enabled | Yes | No |
| Primary use | Gas, governance, staking, treasury and sponsor pay for completed work | Initiative rewards, conviction, reputation |
| Value anchor | Market price | Contribution-backed |

## SPARK Token

### Genesis Allocation

```
Total: 100,000,000 SPARK (100M)

┌─────────────────────┬──────────────┬─────────┐
│ Category            │ Amount       │ %       │
├─────────────────────┼──────────────┼─────────┤
│ Founders            │  5,000,000   │  5%     │
│ Community Pool      │ 95,000,000   │ 95%     │
├─────────────────────┼──────────────┼─────────┤
│ TOTAL               │ 100,000,000  │ 100%    │
└─────────────────────┴──────────────┴─────────┘

Community Pool is distributed to councils via x/split on chain start:
├── Commons Council (50%):    47,500,000 SPARK
├── Technical Council (30%):  28,500,000 SPARK
└── Ecosystem Council (20%):  19,000,000 SPARK

Each figure is the pillar's share: 5% of it goes to the pillar's Operations
Committee (split weights 475 / 25, 285 / 15, 190 / 10 out of 1,000).
```

### Founder Allocation Details

```
Total Founders: 9 (1 Tier 1, 1 Tier 2, 5 Tier 3, 2 Tier 4)
Total Allocation: 5,000,000 SPARK (5%)

┌──────────────────────┬───────┬────────────┬───────────┐
│ Tier                 │ Count │ Per Person │ Total     │
├──────────────────────┼───────┼────────────┼───────────┤
│ Tier 1 (Lead Vocal)  │   1   │ 1,250,000  │ 1,250,000 │
│ Tier 2 (Vocal)       │   1   │   750,000  │   750,000 │
│ Tier 3 (Public)      │   5   │   450,000  │ 2,250,000 │
│ Tier 4 (Anon)        │   2   │   375,000  │   750,000 │
├──────────────────────┼───────┼────────────┼───────────┤
│ TOTAL                │   9   │            │ 5,000,000 │
└──────────────────────┴───────┴────────────┴───────────┘

Tier Descriptions:
- Tier 1: First vocal public founder who recruited the others
- Tier 2: Second vocal public founder
- Tier 3: Public founders including primary technical contributor
- Tier 4: Anonymous supporters
```

### Inflation Model

```
Annual Inflation: 2% - 5% (dynamic based on bonding ratio)

Distribution of Inflation + Fees:
├── Validators/Delegators: 85%
└── Community Pool: 15%

Community Pool, each block, in this order:
├── x/shield gas reserve: up to 200 SPARK per day while shielded execution
│   is enabled
├── x/rep bonded-role reward pools: up to 50% of the pool's daily inflation
│   income (role_reward_inflation_share), only while the pools have headroom
├── x/federation bridge-operator pool: up to 5% of the same income
│   (operator_reward_inflation_share), under the same headroom rule
└── x/split distributes everything that remains:
    ├── Commons Council:    50%
    ├── Technical Council:  30%
    └── Ecosystem Council:  20%
```

**SECURITY: Immutable Inflation Parameters**

The inflation parameters (`inflation_min`, `inflation_max`, `inflation_rate_change`,
`goal_bonded`) are **immutable by design**. They cannot be changed via governance
proposals (`MsgUpdateParams`).

- ✅ **Protected:** Inflation parameters are set at genesis
- ❌ **Blocked:** `x/gov` cannot modify via parameter change proposals
- ✅ **Only changeable:** Through coordinated chain upgrades

This prevents:
- Malicious governance attacks inflating supply
- Sudden monetary policy changes
- Erosion of economic guarantees

The mint module authority is the x/guardian module account. Governance reaches mint only
through `guardian.MsgExec`, whose filter rejects any change to the inflation fields
(`inflation_min`, `inflation_max`, `inflation_rate_change`, `goal_bonded`, `mint_denom`),
so those values change only through a chain upgrade. See
[security-hardening.md](security-hardening.md) and [x/guardian/README.md](../x/guardian/README.md).

### SPARK Utility

1. **Gas Fees**: Pay for transaction execution
2. **Governance**: Vote on x/gov proposals
3. **Staking**: Delegate to validators for rewards
   - Council and committee treasuries may also delegate, through x/commons proposals. All treasuries together are capped at 20% of total bonded stake, their stake has no x/gov voting power, and the rewards are paid into the treasury. See [x-commons-spec.md](x-commons-spec.md) §7.2.
4. **Treasury**: Fund external expenses (audits, infrastructure)
5. **Pay for completed work** (x/rep): SPARK reaches contributors alongside the DREAM an initiative mints, and is never minted for it. A council that approves a budget-backed project with a SPARK budget escrows that SPARK from its treasury, within its per-epoch spend limit; initiatives reserve from it and the assignee is paid on completion, the rest returns to the treasury. Any member or group may also sponsor a single initiative with its own SPARK, the only route for work no council approved. Treasury SPARK per initiative is capped by tier (20 / 200 / 1,200 / 8,000 SPARK), in SPARK terms that deliberately do not track the DREAM budgets: DREAM has no price in SPARK. See [x-rep-spec.md](x-rep-spec.md), "SPARK Pay".
6. **Permanent copies** (x/storage): a request burns a flat request fee (also charged for an added source and a non-requester's dispute) and escrows a per-byte copy fee. The copy fee is paid to the council that funds the storage operator when the copy settles, refunded when the request closes without a copy, and burned when the file is flagged as removed content after an operator has claimed it. See [x-storage-spec.md](x-storage-spec.md) §3.4.

## DREAM Token

### Supply Model

DREAM has no maximum supply. It is minted based on productivity and burned through various sinks, creating a self-regulating economy.

```
Supply Dynamics:
├── Minting tied to completed work
├── Burning from penalties and decay
├── Target: slight net inflation during growth
├── Long-term: equilibrium as ecosystem matures
```

### Minting Sources

```
1. INITIATIVE COMPLETION (Primary)
   ├── Season cap: 100,000 DREAM for all members; one member's completions
   │   may mint at most 15% of it (max_member_initiative_reward_share)
   ├── Completer reward: Budget × 90% (completer_share; no reputation multiplier — see Budget to Reward Calculation)
   ├── Treasury share: Budget × 10% (minted into the x/rep treasury, then recycled — see Treasury Recycling)
   ├── Staker completion bonus: up to Budget × 10%, capped at 3 × the
   │   external stake; nothing when no external staker holds conviction
   └── Review fee: Budget × 5% × the tier's reward_multiplier, to the
       reviewers who filed a verdict

2. SEASONAL STAKING REWARD POOL
   ├── Budget per season: the smallest of 5% of last season's non-staking mints,
   │   1,250 DREAM × (season + 1), and 25,000 DREAM; season 1 opens at 2,500
   ├── Unspent budget carries into the next season (total still ≤ 25,000)
   ├── Each epoch pays min(remaining pool / remaining epochs,
   │   0.05% × total staked), pro-rata
   ├── Small staked base → flat 0.05%/epoch; large staked base → diluted yield
   └── Pool exhaustion = zero rewards until next season

3. COMMITTEE WORK (Interim Compensation)
   ├── Simple: 50 DREAM
   ├── Standard: 150 DREAM
   ├── Complex: 400 DREAM
   ├── Expert: 1000 DREAM
   ├── Epic: 2500 DREAM (2.5 x expert, derived)
   ├── Solo bonus: +50% during bootstrap
   ├── ADJUDICATION: 0 DREAM (civic duty, no compensation)
   ├── Paid only when the Operations Committee approves it by proposal
   │   (MsgApproveInterim from the committee policy); no self-completion
   ├── Capped per season (max_interim_rewards_per_season)
   └── Funded from treasury first; mint only if treasury is empty

   Note: Escalated adjudication decisions (from inconclusive jury
   verdicts) are intentionally uncompensated to ensure committee
   members make these critical decisions on principle, not profit.
   See x-rep-spec.md "Committee Incentive Structure" for details.

4. PARTICIPATION REWARDS
   ├── Jury duty: per-seat share of the disputed budget, paid only to
   │   jurors who vote (no JURY_DUTY interim)
   ├── Referral: 5% of an invitee's earnings to the inviter, for the
   │   accountability window (1 season)
   ├── Federation verifier stipend: 5 DREAM per eligible verifier per
   │   reward epoch, at most 100 DREAM per epoch in total
   └── Forum curation reward: 5 DREAM (curation_dream_reward)

   Voting in governance earns XP (x/season), not DREAM.

   Challenger reward (budget x 20%) on an upheld initiative challenge:
   ├── Booked against max_initiative_rewards_per_season
   ├── Capped at the forfeited self-assign bond when the assignee
   │   concedes (empty response or no response) instead of a verdict
   └── Zero for a challenger related to the work or to the assignee

5. RETROACTIVE PUBLIC GOODS FUNDING
   ├── Budget: 25% of initiative minting that season
   │   ├── Floor: 10,000 DREAM (minted if treasury + ratio < floor)
   │   └── Ceiling: 75,000 DREAM
   ├── Funded from treasury first; mint remainder
   ├── Members nominate content, one member one voice; no DREAM is
   │   staked or locked on a nomination
   ├── Distributed to the top nominations by counted supporters, in
   │   proportion to their supporter counts
   ├── Paid to the content's author, never to the nominator; an author
   │   who is no longer an active member is not paid and that share is
   │   paid to nobody
   ├── Max recipients: 20 per season
   ├── Max per author: 20% of the budget across all the nominations of
   │   their content; the rest of a capped author's share is not paid
   │   or minted
   ├── Min counted supporters: 3 (1 in the test build)
   └── Triggered during season transition (RETRO_REWARDS phase)
```

### Burning Sources

```
1. SLASHING PENALTIES
   ├── Zeroing: 100% of balance, locks included
   ├── Bond slashes: the slashed part of a role bond, an author bond or a
   │   self-assign bond is burned from that bond
   └── A demotion or an upheld initiative challenge cuts reputation by 30%
       (severe_slash_penalty) and burns no DREAM balance

2. FAILED CHALLENGES
   └── Challenger stake burned if challenge rejected

3. FAILED INVITATIONS
   ├── The stake stays locked after acceptance until the outcome is known
   ├── Invitee reaches PROVISIONAL: whole stake released, credit returned
   ├── Invitee zeroed in the accountability window: whole stake burned
   └── Window closes with neither: 15% burned, the rest released

   Burns come out of unlocked DREAM only. A slash burns the lock of the
   escrow being slashed, never another one (BurnLockedDREAM).

4. UNSTAKED DECAY
   ├── Rate: 0.2% per epoch (~52% a year compounded)
   └── Applied to unstaked DREAM only

5. STAKED DECAY
   ├── Rate: 0.025% per epoch (~8.7% annualized)
   ├── Applied to stake records (not bonds or escrow)
   ├── Active stakers outpace decay with seasonal rewards
   └── Abandoned/idle stakes erode over time

6. NEW MEMBER GRACE PERIOD
   ├── Duration: 30 epochs (~1 month)
   └── Both unstaked and staked decay waived for new members

7. TRANSFER TAX
   ├── Rate: 3% of transfer amount
   └── Applied to all DREAM transfers

8. TREASURY OVERFLOW BURN
   ├── Trigger: Treasury balance > MaxTreasuryBalance (100,000 DREAM)
   └── Excess burned each epoch in EndBlocker

9. CREATION FEES
   ├── Project: 5 DREAM
   ├── Initiative on a permissionless project: 1 DREAM (Apprentice),
   │   3 DREAM (Standard)
   ├── Tag: 10 DREAM
   └── Guild: 100 DREAM; username: 10 DREAM (x/season)
```

### Transfer Rules

DREAM has limited transferability to maintain its "earned not bought" nature.

```
ALLOWED TRANSFERS:

1. TIPS
   ├── Purpose: Thank/reward other members
   ├── Max amount: 10 DREAM per tip
   ├── Max per sender: 50 DREAM per epoch
   ├── Recipients: Any member
   └── Tax: 3% burned

2. GIFTS
   ├── Purpose: One-time seed to help an invitee get started
   ├── Max amount: 500 DREAM per invitee, lifetime
   ├── Recipients: Only your invitees
   └── Tax: 3% burned

3. INITIATIVE BOUNTIES (MsgFundInitiativeBounty)
   ├── Purpose: Put DREAM you hold toward work you want done
   ├── Mechanism: Escrowed; paid to the assignee on completion,
   │              refunded if the initiative is closed or rejected
   ├── Caps: total <= the initiative's budget; 100 DREAM per funder per epoch
   ├── Funders: not the assignee, apprentice, or either creator
   └── Tax: 3% burned on release

RECIPIENT LIMIT (tips + bounty payouts):
├── 100 DREAM per epoch, 1,000 DREAM per season per member
└── The binding limit: a buyer can collect from any number of sellers, so
    only a cap on what one account takes in bounds how fast a position can
    be bought. Accumulating 5,000 DREAM by transfer takes at least five
    seasons however many senders cooperate.

PROHIBITED:
├── External market trading
├── IBC transfers
├── Transfers to non-members
├── Any other transfer purpose (there is no uncapped transfer)
└── Buying DREAM with SPARK
```

### DREAM Decay Mechanism

```go
// Applied once per epoch by a bulk EndBlocker pass split across blocks;
// member reads apply any pending decay lazily, so balances are always exact
func ApplyDREAMDecay(member) {
    epochsElapsed := currentEpoch - member.LastDecayEpoch

    // Grace period: new members exempt for first 30 epochs (~1 month)
    if currentEpoch - member.JoinedEpoch < NewMemberDecayGraceEpochs {
        return
    }

    // Unstaked decay: 0.2% per epoch, on liquid DREAM only (StakedDREAM
    // counts every lock: stakes, role bonds, invitation/challenge locks,
    // bounty escrow)
    unstaked := member.Balance - member.StakedDREAM
    if unstaked > 0 {
        unstakedDecay := unstaked * UnstakedDecayRate * epochsElapsed
        member.Balance -= unstakedDecay
        BurnDREAM(unstakedDecay)
    }
    
}

// Staked decay: 0.025% per epoch (~8.7% annualized), once per epoch on each
// stake record (initiative, project, member, tag, content), never on
// the StakedDREAM aggregate: the record, its pool totals and the member's
// aggregate shrink together. Escrow does not erode, so role bonds,
// invitation and challenge locks, bounties and author bonds are exempt.
func DecayStakes() {
    for stake := range StakeRecords() {
        stakedDecay := stake.Amount * StakedDecayRate
        stake.Amount -= stakedDecay
        stake.Staker.StakedDREAM -= stakedDecay
        BurnDREAM(stakedDecay)
    }
}
```

Purpose of decay:
- **Unstaked decay** (0.2%/epoch): Gentle inactivity tax — nudges members to stake without
  forcing panic-staking that would dilute conviction signals. 8:1 ratio vs staked decay
  is enough to incentivize staking without distorting it
- **Staked decay** (0.025%/epoch): Prevents infinite compounding — stakers earning the
  full 0.05%/epoch seasonal yield outpace it, but idle/abandoned stakes erode over time. Applies
  to stake records only: bonds and escrow (bonded roles, invitations, challenges,
  bounties) keep their face value and shrink only when slashed. A role bond is
  not a way around decay: each role's bond is capped and an idle holder's bond is
  unbonded back to the liquid balance (x-rep-spec.md, "Idle-bond limits")
- **Grace period** (30 epochs): Gives new members time to earn and stake DREAM before
  decay applies, preventing onboarding friction
- Creates real system-wide burn pressure regardless of staking behavior

### Genesis DREAM Allocation

```
Founder DREAM (one-time bootstrap):

┌──────────────────────┬───────┬────────────┬─────────┐
│ Tier                 │ Count │ Per Person │ Total   │
├──────────────────────┼───────┼────────────┼─────────┤
│ Tier 1 (Lead Vocal)  │   1   │    5,000   │   5,000 │
│ Tier 2 (Vocal)       │   1   │    3,500   │   3,500 │
│ Tier 3 (Public)      │   5   │    2,500   │  12,500 │
│ Tier 4 (Anon)        │   2   │    2,000   │   4,000 │
├──────────────────────┼───────┼────────────┼─────────┤
│ TOTAL                │   9   │            │  25,000 │
└──────────────────────┴───────┴────────────┴─────────┘

This is the ONLY pre-minted DREAM.
All future DREAM must be earned through contribution.
```

### Founder Invitation Credits

```
┌──────────────────────┬───────┬────────────┬─────────┐
│ Tier                 │ Count │ Per Person │ Total   │
├──────────────────────┼───────┼────────────┼─────────┤
│ Tier 1 (Lead Vocal)  │   1   │     10     │    10   │
│ Tier 2 (Vocal)       │   1   │      7     │     7   │
│ Tier 3 (Public)      │   5   │      5     │    25   │
│ Tier 4 (Anon)        │   2   │      3     │     6   │
├──────────────────────┼───────┼────────────┼─────────┤
│ TOTAL                │   9   │            │    48   │
└──────────────────────┴───────┴────────────┴─────────┘

Credits allow inviting new members.
One credit returns when an invitee reaches Provisional, and each season
resets a member's credits to the allowance of their trust level
(0 / 5 / 10 / 10 / 20 from New to Core).
```

## Treasury Recycling

The 10% treasury share from every completed initiative flows into the x/rep module treasury.
This DREAM is **recycled** (not minted fresh) to fund operational costs before minting new tokens.

### Treasury Outflow Priority

```
1. INTERIM COMPENSATION (first priority)
   ├── Committee work (jury duty, project approval, etc.) paid from treasury
   ├── If treasury has sufficient balance: pay from treasury, zero new minting
   ├── If treasury is empty: mint fresh DREAM (fallback)
   └── Reduces inflationary pressure from committee operations

2. RETROACTIVE PUBLIC GOODS FUNDING (second priority)
   ├── Season-end retro PGF budget drawn from treasury first
   ├── Remainder (if budget > treasury) is minted
   └── During high-activity seasons, treasury may cover the full retro budget

3. OVERFLOW BURN (enforced each epoch)
   ├── Threshold: MaxTreasuryBalance = 100,000 DREAM
   ├── If balance > threshold: excess burned in EndBlocker
   └── Prevents unbounded treasury accumulation
```

### Why This Matters

Without recycling, the 10% treasury share is a dead sink — DREAM enters the treasury
and never leaves, reducing circulating supply while the system mints fresh DREAM for
interims and retro PGF elsewhere. Treasury recycling turns this into a closed loop:

```
Initiative completion → 10% to treasury → funds interims + retro PGF
                                        → excess burned
                                        → only mint if treasury empty
```

This reduces net minting by the amount the treasury can cover, creating a natural
dampening effect on inflation during high-activity periods.

## Initiative Reward Economics

### Budget to Reward Calculation

```
Initiative Budget: B (DREAM)

Completer Reward = B × completer_share (0.90)
Treasury Reward  = B × treasury_share  (0.10)

Example:
├── Budget: 500 DREAM
├── Completer gets: 500 × 0.90 = 450 DREAM
└── Treasury gets: 500 × 0.10 = 50 DREAM
```

Reputation gates *access* to the reward, not its size: a member needs the
tier's `min_reputation` to take the initiative, the tier's `reputation_cap`
bounds the reputation the completion grants, and the tier's
`reward_multiplier` scales the review fee pool (`ReviewFeePool`), never the
completer's payout. An earlier design scaled the completer reward by the
completer's reputation relative to the tier cap (`max(0.1, min(R/C, 1))`);
it was never built, and the `min_reputation_multiplier` param that would have
floored it was removed as dead. The season cap `max_initiative_rewards_per_season`
bounds the total minted either way.

### SPARK Alongside the DREAM Reward

The budget above is DREAM and it is minted. An initiative may also pay its
assignee SPARK, which is never minted: every amount was escrowed first.

```
Two payers:

1. PROJECT SPARK (budget-backed projects)
   ├── Source: the treasury of the council or Operations Committee that
   │           approves the project, moved into escrow at approval
   ├── Limit:  the body's MaxSpendPerEpoch (10,000 SPARK for an Operations
   │           Committee, 500,000 for a council, at the bootstrap values)
   ├── Each initiative reserves a spark_reward at creation:
   │   ├── at most its DREAM share of the project
   │   │   (spark_reward / approved_spark <= budget / approved_budget)
   │   └── at most its tier's max_spark
   └── Unspent SPARK returns to the treasury when the project ends

2. SPONSORSHIP (any initiative, the only route for permissionless work)
   ├── Source: an active member's own SPARK, or a treasury by proposal
   ├── Not the assignee, apprentice or either creator; a body never
   │   sponsors work held by one of its own members
   ├── Minimum 1 SPARK; reclaimable while the initiative is unassigned
   └── A body's sponsorship counts toward the tier's max_spark

Tier caps on treasury SPARK per initiative:
├── Apprentice: 20 SPARK
├── Standard:   200 SPARK
├── Expert:     1,200 SPARK
└── Epic:       8,000 SPARK

Example (project approved with 1,000 DREAM and 500 SPARK):
├── Initiative budget: 100 DREAM (a tenth of the project), Standard tier
├── Largest spark_reward: min(50 share, 200 tier cap) = 50 SPARK
└── On completion the assignee receives 90 DREAM and 50 SPARK
```

SPARK is paid in full and liquid at the same point as the DREAM reward, so it
passes the same conviction, review and challenge-period conditions, and it is
refunded or released on every other outcome. There is no tax, treasury share
or recipient limit on it: those rules keep DREAM from becoming a currency,
and SPARK already is one. The tier caps are set in SPARK terms and
deliberately do not track the DREAM budgets, so that no DREAM price in SPARK
can be read off them. Why it exists: members who do the work earn DREAM,
while x/gov votes by staked SPARK; this is how SPARK reaches contributors.
See [x-rep-spec.md](x-rep-spec.md), "SPARK Pay".

### Staker Reward Calculation

```
Season Budget: B = min(5% × last season's non-staking mints,
                       1,250 DREAM × (season + 1),
                       25,000 DREAM)
                   + unspent budget carried over (total ≤ 25,000)
Epochs Per Season: N (150)
Yield Cap: Y (0.05% per epoch)
Staker's Stake: S (DREAM)
Total Staked (all stakers): T (DREAM)

Epoch Reward Slice: R = min(remaining pool / remaining epochs, Y × T)
Staker Epoch Reward = R × (S / T)
Crossover: the yield cap binds while T < B / (N × Y)

Example (Season 1, budget 2,500 DREAM, total staked = 20,000 DREAM):
├── Crossover: 2,500 / (150 × 0.0005) = 33,333 DREAM, so the yield cap binds
├── Epoch slice: 0.05% × 20,000 = 10 DREAM
├── Your stake: 1,000 DREAM
├── Your epoch reward: 10 × (1,000 / 20,000) = 0.5 DREAM
├── Your season reward: 0.5 × 150 = 75 DREAM (7.5%)
├── Staked decay over the season: ~37 DREAM
├── Net: about +3.8% for the season

Example (Season 1, budget 2,500 DREAM, total staked = 100,000 DREAM):
├── Above the crossover, so the pool is divided
├── Epoch slice: 2,500 / 150 = 16.7 DREAM
├── Your stake: 1,000 DREAM
├── Your season reward: 2,500 × (1,000 / 100,000) = 25 DREAM (2.5%)
├── Staked decay over the season: ~37 DREAM
├── Net: about -1.2% for the season, before any completion bonus

Note: Below the crossover every stake earns the same flat rate. Above
it, yield falls as the staked base grows and drops below staked decay
at twice the crossover. The completion bonus, paid only when the work
ships, is then what makes a stake worth holding.
```

### Conviction Calculation

```
Stake Amount: S (DREAM)
Time Staked: T (epochs)
Half-Life: H (7 epochs)
Staker Reputation in the initiative's tags: R
Reputation Weight: W = 1 + R / 1000 (1.0 for an untagged initiative)

Time Factor = min(1, T / (2 × H))   (linear; full weight after 2 half-lives)
Raw Conviction = S × Time Factor × W   (summed over the staker's stakes)
Conviction = sqrt(Raw)   (per staker, capped at 35% of the required amount)
Required Conviction = 0.2 × sqrt(Budget)   (conviction_per_dream)

Example after 7 epochs:
├── Stake: 1000 DREAM, reputation 100 (W = 1.1)
├── Raw: 1000 × 0.5 × 1.1 = 550
├── After sqrt: sqrt(550) = 23.5 conviction units
```

## Economic Sustainability

### Treasury Income (SPARK)

```
Annual SPARK Income Estimate (Year 1):

Inflation (at 4% average):
├── Total supply: 100M
├── New SPARK: 4M
├── To community pool (15%): 600K
├── To councils: 600K SPARK/year

Transaction Fees:
├── Assume 1M transactions/year
├── Average fee: 0.1 SPARK
├── Total fees: 100K SPARK
├── To community pool (15%): 15K
├── To councils: 15K SPARK/year

Total to councils: ~615K SPARK/year
├── Commons (50%): ~307K SPARK
├── Technical (30%): ~185K SPARK
└── Ecosystem (20%): ~123K SPARK

This is the ceiling. Before x/split runs, x/rep may claim up to half of the
pool's inflation income (300K of the 600K above) for bonded-role pay,
x/federation up to 5% of it for bridge operators, and x/shield up to
200 SPARK a day for its gas reserve. Each takes only what its pools have
room for, so with idle roles the councils receive close to the full amount.
```

### Treasury Outflow (SPARK)

A council or Operations Committee spends SPARK only by proposal and inside
its per-epoch limit (`MaxSpendPerEpoch`). These outflows all draw on that one
allowance:

```
├── Direct spends (MsgSpendFromCommons)
├── Recurring spends (each claim is checked and debited)
├── Treasury staking (a delegation counts as a spend; rewards return)
├── Project SPARK escrowed when a project is approved
│   (returned if unspent, so only what assignees earn is an outflow)
└── Initiative sponsorships
```

Paying contributors therefore competes with the other uses of the same
epoch allowance, and cannot exceed it. A tag budget a body funds in x/rep is
escrowed by proposal as well, but is not debited from the allowance.

### DREAM Equilibrium

```
Target: Minting ≈ Burning (slight inflation during growth)

Season 1 Projection (conservative, 200 initiatives, avg 300 DREAM):

GROSS MINTING:
├── Initiative completion (completer share): 54,000 DREAM
├── Initiative treasury share (recycled):     6,000 DREAM → treasury
├── Seasonal staking pool:                    2,500 DREAM (season 1 budget)
├── Committee work:                           5,000 DREAM
├── Retroactive public goods:                15,000 DREAM (25% of 60K)
├── Gross total:                            ~76,500 DREAM

TREASURY RECYCLING OFFSET:
├── Treasury receives: 6,000 DREAM (initiative shares)
├── Treasury funds interims: -5,000 DREAM (covers committee work)
├── Treasury funds retro PGF: -1,000 DREAM (partial cover)
├── Net treasury change: 0 DREAM
├── Net minting avoided: -6,000 DREAM (interims + partial retro funded by treasury)
├── Actual new DREAM minted: ~70,500 DREAM

BURNS:
├── Unstaked decay (0.2%/epoch on ~50K avg):  ~3,000 DREAM
├── Staked decay (0.025%/epoch on ~200K):     ~7,500 DREAM
├── Failed challenges:                        ~2,000 DREAM
├── Transfer tax:                             ~1,000 DREAM
├── Slashing:                                 ~2,000 DREAM
├── Total burned:                            ~15,500 DREAM

NET: +55,000 DREAM circulating

Key differences from original model:
├── Staking rewards bounded by the season budget, 2.5K in season 1 (was uncapped ~10K but would grow)
├── Staked decay adds ~7.5K burn (was zero) — primary burn mechanism
├── Unstaked decay reduced to ~3K (was ~20K) — conviction signal quality > burn volume
├── Treasury recycling offsets ~6K minting (was zero)
├── Retro PGF reduced to 15K (was fixed 50K)
├── Mint/burn ratio: about 4.5:1 (was 5:1, improves as supply grows due to proportional burn)
```

### Long-term Sustainability

```
Growth Phase (Years 1-3):
├── Net DREAM inflation: 3-7% per season (reduced from 5-10%)
├── Seasonal staking pool caps reward minting
├── Treasury recycling absorbs increasing share of operational costs
├── Staked decay creates burn floor proportional to total supply
├── Purpose: Bootstrap ecosystem with controlled inflation

Maturity Phase (Years 3+):
├── Target: Burn rate ≈ mint rate
├── Staked decay scales with supply (larger supply → more burn)
├── Seasonal pool APY naturally decreases as more DREAM exists
├── Treasury overflow burns excess during high-activity periods
├── Equilibrium is mechanically enforced, not assumed

Equilibrium Mechanics (why convergence is guaranteed):
├── Minting: Capped (seasonal pool) + linear (initiative budgets)
├── Burning: Proportional to total supply (staked + unstaked decay)
├── As supply grows, burn grows proportionally but minting is capped
├── Crossover point: when proportional burns ≥ capped + linear minting
├── Governance can tune MaxStakingRewardsPerSeason down to accelerate

Key Metrics to Monitor (via QueryDreamSupplyStats, QueryMintBurnRatio):
├── DREAM velocity (transfers per DREAM)
├── Stake ratio (staked / total) — via QueryDreamSupplyStats
├── Mint/burn ratio per season — via QueryMintBurnRatio
├── Effective APY — via QueryEffectiveApy
├── Treasury balance and flows — via QueryTreasuryStatus
├── Initiative completion rate
└── Member retention
```

## Anti-Gaming Mechanisms

### Preventing Fake Initiatives

```
1. Project budgets approved by Operations
   └── Can't create budget from nothing

2. External conviction required (50%)
   ├── Need non-affiliated stakers
   └── A NEW staker counts for 25% and a PROVISIONAL one for 50%
       toward this floor, so freshly invited accounts cannot fill it

3. Reputation gates rewards
   └── Below the tier's min_reputation = cannot take the initiative

4. Challenge period
   └── Community can dispute

5. Human verification
   └── No auto-completion

6. SPARK on an initiative is bounded three ways
   ├── It comes only from an escrow a treasury or a sponsor paid into
   │   (a permissionless project never holds project SPARK)
   ├── A project creator cannot concentrate the project's SPARK in one
   │   small initiative: the share rule ties it to the DREAM budget
   └── A committee cannot attach a large SPARK reward to a weakly gated
       tier: max_spark caps what one completion can extract
```

### Preventing Sybil Attacks

```
1. Invitation cost (stake required, 1.1x more per invitation)
2. Time to build trust (seasons)
3. Invitation chain tracking
4. Inviter stake at risk (burned if the invitee is zeroed)
5. Discounted external conviction from NEW and PROVISIONAL stakers
6. Quadratic influence (diminishing returns)
```

### Gaming Analysis

```
Attack: Create fake initiative, complete yourself

Requirements:
├── Project with approved budget (need Ops approval), or a permissionless
│   project (ESTABLISHED creator, Standard tier at most, 25% self-assign bond)
├── External conviction (need non-affiliated stakers; 75% and at least
│   three independent stakers when self-assigned)
├── Pass challenge period (human review possible)

Even if successful:
├── One account mints at most 15% of the season cap
├── Low reputation = locked out of the higher tiers
├── All initiative minting is bounded by the season cap
└── Inviter at risk if new account

Conclusion: Not profitable at scale
```

## Parameter Governance

### Adjustable Parameters

```
Economic:
├── MaxStakingRewardsPerSeason: Currently 25,000 DREAM (seasonal pool cap)
├── UnstakedDecayRate: Currently 0.2%/epoch
├── StakedDecayRate: Currently 0.025%/epoch
├── NewMemberDecayGraceEpochs: Currently 30 (~1 month)
├── TransferTaxRate: Currently 3%
├── CompleterShare: Currently 90%
├── TreasuryShare: Currently 10%

Treasury:
├── MaxTreasuryBalance: Currently 100,000 DREAM (excess burned)
├── TreasuryFundsInterims: Currently true
├── TreasuryFundsRetroPgf: Currently true

Retro PGF:
├── RetroRewardBudgetRatio: Currently 25% of initiative minting
├── RetroRewardBudgetMin: Currently 10,000 DREAM
├── RetroRewardBudgetMax: Currently 75,000 DREAM

Initiative Tiers:
├── MinReputation per tier
├── MaxBudget per tier
├── ReputationCap per tier
├── RewardMultiplier per tier (scales the review fee pool, not the completer reward)
├── MaxSpark per tier: Currently 20 / 200 / 1,200 / 8,000 SPARK (treasury SPARK
│   one initiative may carry; governance only)

SPARK Pay:
├── MinInitiativeSponsorship: Currently 1 SPARK (operational; 0 disables)

Conviction:
├── HalfLifeEpochs: Currently 7
├── ExternalConvictionRatio: Currently 50% (75% for self-assigned work)
├── MaxConvictionSharePerMember: Currently 35%

Challenges:
├── MinChallengeStake: Currently 50 DREAM
├── ChallengerRewardRate: Currently 20% (season-capped; see Minting Sources)
├── JurySize: Currently 5
```

### Change Process

```
Operational Parameters (MsgUpdateOperationalParams):
├── Signer (x/rep): one member of the Commons Operations Committee, the
│   committee or Commons Council policy (an executed proposal), or x/gov
├── Out of its reach: epoch_blocks (fixed at genesis) and
│   season_duration_epochs (governance only)
├── A committee proposal passes at 50% of the committee, with 5 days of
│   voting and 1 day before execution (mainnet)

Governance-Only Parameters (MsgUpdateParams):
├── Proposer: any SPARK holder (x/gov deposit)
├── Approval: x/gov vote of staked SPARK
├── Timeline: 5 days voting (mainnet)
├── Examples: tier configs incl. MaxSpark, self-assign bond rates,
│   invitation_stake_burn_rate, role bond caps

Immutable (chain upgrade only):
├── SPARK inflation bounds (x/guardian rejects any change)
├── Committee size limits (2-5 members)
├── The CC0 content license
```
