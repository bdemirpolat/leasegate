// Made-up HR data.
const hr = db.getSiblingDB("hr");
const pick = (list) => list[Math.floor(Math.random() * list.length)];
const teams = ["backend", "web", "sales", "finance"];

hr.employees.insertMany(
  Array.from({ length: 120 }, (_, i) => ({
    _id: i + 1,
    name: `Employee ${i + 1}`,
    team: pick(teams),
    started_at: new Date(Date.now() - Math.random() * 5 * 365 * 86400000),
  })),
);
hr.salaries.insertMany(
  Array.from({ length: 120 }, (_, i) => ({
    _id: i + 1,
    employee_id: i + 1,
    monthly: 2000 + Math.floor(Math.random() * 6000),
    currency: "EUR",
  })),
);
