const examples = [
  {
    "area": "Operations",
    "topic": "Atlas rollbacks",
    "question": "Who approves an Atlas rollback?",
    "sources": [
      {
        "kind": "runbook",
        "title": "Atlas release runbook",
        "body": "The incident commander approves an Atlas rollback. After approval, the release engineer restores the previous stable version and records the reason in the incident log.",
        "answer": "The incident commander approves the rollback."
      },
      {
        "kind": "decision",
        "title": "Release policy update",
        "body": "Atlas rollbacks require approval from the release manager. Record the approval in the release ticket before restoring an earlier version.",
        "answer": "The release manager approves the rollback."
      }
    ]
  },
  {
    "area": "Support",
    "topic": "Refund window",
    "question": "How long is the Nimbus refund window?",
    "sources": [
      {
        "kind": "document",
        "title": "Nimbus refund policy",
        "body": "The Nimbus refund window lasts 14 calendar days from purchase. Customers can request a refund through the billing portal.",
        "answer": "Customers have 14 calendar days from purchase."
      },
      {
        "kind": "thread",
        "title": "Support policy discussion",
        "body": "Our team agreed to extend the Nimbus refund window to 30 days from purchase and update the billing portal.",
        "answer": "Customers have 30 days from purchase."
      }
    ]
  },
  {
    "area": "Finance",
    "topic": "Monthly close",
    "question": "When is invoice reconciliation due?",
    "sources": [
      {
        "kind": "runbook",
        "title": "Monthly close checklist",
        "body": "Invoice reconciliation is due on the third business day of each month. Upload the ledger before the close meeting.",
        "answer": "Reconcile invoices by the third business day of the month."
      },
      {
        "kind": "decision",
        "title": "Finance planning notes",
        "body": "Invoice reconciliation is due on the second business day of each month under the revised close schedule.",
        "answer": "Reconcile invoices by the second business day of the month."
      }
    ]
  },
  {
    "area": "Engineering",
    "topic": "Queue migration",
    "question": "Why did Atlas switch to durable queues?",
    "sources": [
      {
        "kind": "decision",
        "title": "Architecture decision 42",
        "body": "Atlas switched to durable queues so that a deploy cannot drop accepted jobs. Recovery after a restart was the main requirement.",
        "answer": "The team wanted accepted jobs to survive deploys."
      },
      {
        "kind": "incident",
        "title": "Atlas incident review",
        "body": "We moved Atlas to durable queues to reduce database contention during peak traffic. Job recovery was a secondary consideration.",
        "answer": "The team wanted to reduce database contention at peak traffic."
      }
    ]
  }
];
