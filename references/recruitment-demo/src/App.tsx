/* 招聘演示副本，已适配虚构数据与本地运行。 */
/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import React, { useState, useEffect } from 'react';
import LoginScreen from './components/LoginScreen';
import DashboardScreen from './components/DashboardScreen';
import ExternalInterviewEntry from './components/ai-interview/external-interview-entry';
import { UserAccount, Enterprise, Candidate, JobPosition } from './types';
import {
  INITIAL_COMPANIES,
  INITIAL_USERS,
  INITIAL_CANDIDATES,
  INITIAL_POSITIONS
} from './mockData';

export default function App() {
  const [externalMode, setExternalMode] = useState<'candidate' | 'business' | null>(() => {
    if (window.location.hash.startsWith('#/candidate-interview')) return 'candidate';
    if (window.location.hash.startsWith('#/business-interview')) return 'business';
    return null;
  });

  useEffect(() => {
    const handleHashChange = () => {
      if (window.location.hash.startsWith('#/candidate-interview')) setExternalMode('candidate');
      else if (window.location.hash.startsWith('#/business-interview')) setExternalMode('business');
      else setExternalMode(null);
    };
    window.addEventListener('hashchange', handleHashChange);
    return () => window.removeEventListener('hashchange', handleHashChange);
  }, []);

  // Database store with LocalStorage fallbacks
  const [users, setUsers] = useState<UserAccount[]>(() => {
    const saved = localStorage.getItem('s_users');
    return saved ? JSON.parse(saved) : INITIAL_USERS;
  });

  const [companies, setCompanies] = useState<Enterprise[]>(() => {
    const saved = localStorage.getItem('s_companies');
    return saved ? JSON.parse(saved) : INITIAL_COMPANIES;
  });

  const [candidates, setCandidates] = useState<Candidate[]>(() => {
    const saved = localStorage.getItem('s_candidates');
    return saved ? JSON.parse(saved) : INITIAL_CANDIDATES;
  });

  const [positions, setPositions] = useState<JobPosition[]>(() => {
    const saved = localStorage.getItem('s_positions');
    return saved ? JSON.parse(saved) : INITIAL_POSITIONS;
  });

  // Current session states
  const [currentUser, setCurrentUser] = useState<UserAccount | null>(null);
  const [activeCompany, setActiveCompany] = useState<Enterprise | null>(null);
  const [associatedCompanies, setAssociatedCompanies] = useState<Enterprise[]>([]);

  // Sync state pools with LocalStorage
  useEffect(() => {
    localStorage.setItem('s_users', JSON.stringify(users));
  }, [users]);

  useEffect(() => {
    localStorage.setItem('s_companies', JSON.stringify(companies));
  }, [companies]);

  useEffect(() => {
    localStorage.setItem('s_candidates', JSON.stringify(candidates));
  }, [candidates]);

  useEffect(() => {
    localStorage.setItem('s_positions', JSON.stringify(positions));
  }, [positions]);

  // Hook to handle login execution and selection
  const handleLoginConfirm = (
    user: UserAccount,
    activeComp: Enterprise,
    allUsersComps: Enterprise[]
  ) => {
    setCurrentUser(user);
    setActiveCompany(activeComp);
    setAssociatedCompanies(allUsersComps);
  };

  const handleCompanyChange = (newCompany: Enterprise) => {
    setActiveCompany(newCompany);
  };

  const handleAddUser = (user: UserAccount) => {
    setUsers((prev) => {
      const idx = prev.findIndex(u => u.phone === user.phone);
      if (idx > -1) {
        const copy = [...prev];
        copy[idx] = user;
        return copy;
      }
      return [...prev, user];
    });
  };

  const handleAddCompany = (company: Enterprise) => {
    setCompanies((prev) => [...prev, company]);
  };

  const handleAddJobPosition = (pos: JobPosition) => {
    setPositions((prev) => [pos, ...prev]);
  };

  const handleUpdateCandidateStatus = (candidateId: string, newStatus: Candidate['status']) => {
    setCandidates((prev) => {
      return prev.map(c => {
        if (c.id === candidateId) {
          return { ...c, status: newStatus, updateTime: new Date().toLocaleDateString() };
        }
        return c;
      });
    });
  };

  const handleLogout = () => {
    setCurrentUser(null);
    setActiveCompany(null);
    setAssociatedCompanies([]);
  };

  const handleDemoReset = () => {
    setCandidates(INITIAL_CANDIDATES);
    setPositions(INITIAL_POSITIONS);
    localStorage.setItem('s_candidates', JSON.stringify(INITIAL_CANDIDATES));
    localStorage.setItem('s_positions', JSON.stringify(INITIAL_POSITIONS));
    localStorage.removeItem('talent_pool_folders');
  };

  if (externalMode) {
    return (
      <ExternalInterviewEntry
        mode={externalMode}
        candidates={candidates}
        positions={positions}
        onExit={() => { window.location.hash = ''; setExternalMode(null); }}
      />
    );
  }

  return (
    <div className="min-h-screen bg-neutral-50 selection:bg-black selection:text-white">
      {currentUser && activeCompany ? (
        <DashboardScreen
          user={currentUser}
          activeCompany={activeCompany}
          allCompanies={associatedCompanies}
          mockCandidates={candidates}
          mockPositions={positions}
          onSetCandidates={setCandidates}
          onSetPositions={setPositions}
          onCompanySwitch={handleCompanyChange}
          onLogout={handleLogout}
          onAddPosition={handleAddJobPosition}
          onUpdateCandidateStatus={handleUpdateCandidateStatus}
          onResetDemo={handleDemoReset}
        />
      ) : (
        <LoginScreen
          mockUsers={users}
          mockCompanies={companies}
          onAddUser={handleAddUser}
          onAddCompany={handleAddCompany}
          onLoginSuccess={handleLoginConfirm}
        />
      )}
    </div>
  );
}
