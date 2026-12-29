# Salary register template

The EPF ECR and the ESIC monthly contribution file are prepared from the month's salary
register, uploaded on the Documents tab under "Salary register" for the month. The register must be
a CSV file with this header row, in this order:

```
employee_code,name,uan,esic_ip,gross_wages,epf_wages,days_paid,ncp_days,eps_member,last_working_day,esic_reason
```

| Column | What to enter |
| --- | --- |
| employee_code | The employee's code (any text) |
| name | The name as in the UAN (EPF) and ESIC records |
| uan | 12-digit UAN; empty when the employee is not in EPF |
| esic_ip | 10-digit ESIC insurance number; empty when not covered by ESIC |
| gross_wages | Gross wages of the month in rupees, such as 18000.00 |
| epf_wages | Wages on which EPF is paid (at most the gross wages) |
| days_paid | Days for which wages were paid |
| ncp_days | Days without pay (non-contributory period) |
| eps_member | Y when the employee is in the pension scheme (EPS), else N |
| last_working_day | DD-MM-YYYY, only when the employee left in the month |
| esic_reason | ESIC's reason code for zero working days, when there is one |

Every rate and ceiling (EPF 12%, EPS 8.33% up to Rs 15,000, ESI 0.75% and 3.25% up to Rs 21,000)
is data in the database and needs CA check. The ECR follows EPFO's ECR 2.0 layout (eleven fields
separated by `#~#`); the ESIC file is an Excel workbook with ESIC's template columns, to be saved
as Excel 97-2003 (.xls) before upload. A file in another layout is refused with the reason.
